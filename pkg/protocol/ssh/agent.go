package ssh

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/dyike/mirage/pkg/protocol/sessionwire"
	"github.com/klauspost/compress/zstd"
	cryptossh "golang.org/x/crypto/ssh"
)

//go:generate python3 ../../../scripts/build-session-agent.py
//go:embed agentassets
var agentFiles embed.FS

// withSession also bounds the wait for the server to accept a new channel.
func withSession(ctx context.Context, client *cryptossh.Client, run func(*cryptossh.Session) ([]byte, error)) ([]byte, error) {
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		s, err := client.NewSession()
		if err != nil {
			done <- result{err: err}
			return
		}
		defer s.Close()
		stop := context.AfterFunc(ctx, func() { s.Close() })
		defer stop()
		if ctx.Err() != nil {
			done <- result{err: ctx.Err()}
			return
		}
		data, err := run(s)
		done <- result{data, err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-done:
		return r.data, r.err
	}
}

func execCaptured(ctx context.Context, client *cryptossh.Client, command string, stdin io.Reader) ([]byte, error) {
	return withSession(ctx, client, func(s *cryptossh.Session) ([]byte, error) {
		var out sessionInfoBuffer
		s.Stdout, s.Stderr, s.Stdin = &out, &out, stdin
		err := s.Run(command)
		return out.Bytes(), err
	})
}
func shellQuote(s string) string  { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func posix(command string) string { return "sh -c " + shellQuote(command) }

func ensureAgent(ctx context.Context, client *cryptossh.Client, install bool) (string, error) {
	output, err := execCaptured(ctx, client, "uname -s; uname -m", nil)
	if err != nil {
		return "", fmt.Errorf("Mirage persistent terminals require a Mac/Linux SSH host: %w", err)
	}
	fields := strings.Fields(string(output))
	if len(fields) != 2 {
		return "", errors.New("could not detect remote session platform; choose Temporary terminal")
	}
	system := map[string]string{"Linux": "linux", "Darwin": "darwin"}[fields[0]]
	arch := map[string]string{"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}[fields[1]]
	if system == "" || arch == "" {
		return "", fmt.Errorf("persistent terminals support Mac/Linux amd64 and arm64, got %s; choose Temporary terminal", strings.TrimSpace(string(output)))
	}
	packed, err := agentFiles.ReadFile("agentassets/" + system + "-" + arch + ".zst")
	if err != nil {
		return "", errors.New("persistent terminal helper missing from this build; run scripts/build-session-agent.py")
	}
	zr, err := zstd.NewReader(bytes.NewReader(packed))
	if err != nil {
		return "", err
	}
	binary, err := io.ReadAll(io.LimitReader(zr, 32<<20))
	zr.Close()
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(binary)
	id := hex.EncodeToString(digest[:])
	path := "\"$HOME/.mirage/bin/session-" + id + "\""
	if out, e := execCaptured(ctx, client, posix("test -x "+path+" && "+path+" version"), nil); e == nil && strings.TrimSpace(string(out)) == strconv.Itoa(sessionwire.Version) {
		return path, nil
	}
	if !install {
		return "", errors.New("No Mirage helper on this host yet. Open a persistent terminal to install it.")
	}
	// Upload over the already authenticated SSH channel. Unique temp paths and
	// atomic rename keep interrupted or concurrent installs from executing a partial file.
	command := `set -eu; umask 077; mkdir -p "$HOME/.mirage/bin"; tmp=$(mktemp "$HOME/.mirage/bin/upload.XXXXXXXX"); trap 'rm -f "$tmp"' EXIT HUP INT TERM; cat > "$tmp"; ` +
		`if command -v sha256sum >/dev/null 2>&1; then actual=$(sha256sum "$tmp"); else actual=$(shasum -a 256 "$tmp"); fi; ` +
		`test "${actual%% *}" = '` + id + `'; chmod 700 "$tmp"; mv -f "$tmp" ` + path + `; ` + path + ` version`
	output, err = execCaptured(ctx, client, posix(command), bytes.NewReader(binary))
	if err != nil {
		return "", fmt.Errorf("could not install Mirage session helper in ~/.mirage/bin: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if strings.TrimSpace(string(output)) != strconv.Itoa(sessionwire.Version) {
		return "", errors.New("unexpected Mirage helper version")
	}
	return path, nil
}

type agentInput struct {
	mu   sync.Mutex
	pipe io.WriteCloser
}

func (w *agentInput) send(m sessionwire.Message) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return sessionwire.Write(w.pipe, m)
}
func (w *agentInput) Write(p []byte) (int, error) {
	sent := 0
	for len(p) > 0 {
		n := min(len(p), 64<<10)
		if err := w.send(sessionwire.Message{Type: "input", Data: p[:n]}); err != nil {
			return sent, err
		}
		sent += n
		p = p[n:]
	}
	return sent, nil
}
func (w *agentInput) Close() error { return w.pipe.Close() }

func openAgent(ctx context.Context, client *cryptossh.Client, cfg Config) (*Client, error) {
	path, err := ensureAgent(ctx, client, true)
	if err != nil {
		return nil, err
	}
	shell, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	stdin, err := shell.StdinPipe()
	if err != nil {
		shell.Close()
		return nil, err
	}
	stdout, err := shell.StdoutPipe()
	if err != nil {
		shell.Close()
		return nil, err
	}
	var stderr sessionInfoBuffer
	shell.Stderr = &stderr
	cols, rows := max(1, min(sessionwire.MaxColumns, cfg.Columns)), max(1, min(sessionwire.MaxRows, cfg.Rows))
	if err = shell.Start(posix("exec " + path + " attach " + shellQuote(cfg.PersistentSession) + fmt.Sprintf(" %d %d", cols, rows))); err != nil {
		shell.Close()
		return nil, err
	}
	first, err := sessionwire.Read(stdout)
	if err != nil {
		shell.Close()
		return nil, fmt.Errorf("remote session startup failed: %w", err)
	}
	if first.Type != "screen" || !sessionwire.ValidSize(first.Columns, first.Rows) {
		shell.Close()
		return nil, errors.New("remote session did not provide its screen")
	}
	deliver := func(m sessionwire.Message) error {
		if !sessionwire.ValidSize(m.Columns, m.Rows) {
			return errors.New("invalid remote screen size")
		}
		if cfg.Snapshot != nil {
			return cfg.Snapshot(m)
		}
		if cfg.Output != nil {
			_, err := cfg.Output.Write(m.Data)
			return err
		}
		return nil
	}
	if err = deliver(first); err != nil {
		shell.Close()
		return nil, err
	}
	c := &Client{client: client, shell: shell, Input: &agentInput{pipe: stdin}, agentPath: path, agentName: cfg.PersistentSession, agentDone: make(chan error, 1)}
	go func() {
		var readErr error
		var ended bool
		for {
			m, e := sessionwire.Read(stdout)
			if e != nil {
				readErr = e
				break
			}
			if m.Type == "ended" {
				ended = true
				break
			}
			if m.Type != "screen" {
				readErr = errors.New("remote session detached")
				break
			}
			if e = deliver(m); e != nil {
				readErr = e
				break
			}
		}
		// On clean EOF from the persistent session helper, close stdin and let
		// sshd deliver exit-status before closing the channel; force-close on
		// protocol or frame errors so Wait cannot hang.
		if !ended && !errors.Is(readErr, io.EOF) {
			_ = shell.Close()
		} else {
			_ = stdin.Close()
		}
		waitErr := shell.Wait()
		_ = shell.Close()
		if ended || (errors.Is(readErr, io.EOF) && waitErr == nil) {
			c.agentDone <- nil
			return
		}
		if waitErr != nil {
			readErr = fmt.Errorf("remote session disconnected: %w", waitErr)
		}
		c.agentDone <- readErr
	}()
	return c, nil
}

func (c *Client) agentSessions(ctx context.Context) ([]SessionInfo, error) {
	c.agentMu.Lock()
	defer c.agentMu.Unlock()
	path := c.agentPath
	if path == "" {
		var err error
		path, err = ensureAgent(ctx, c.client, false)
		if err != nil {
			return nil, err
		}
		c.agentPath = path
	}
	out, err := execCaptured(ctx, c.client, posix(path+" list"), nil)
	if err != nil {
		return nil, fmt.Errorf("could not list Mirage sessions: %w", err)
	}
	var entries []sessionwire.Message
	if err = json.Unmarshal(out, &entries); err != nil {
		return nil, err
	}
	items := make([]SessionInfo, 0, len(entries))
	for _, m := range entries {
		if sessionwire.ValidName(m.Name) {
			items = append(items, SessionInfo{Name: m.Name, Title: m.Title, Directory: m.Directory, Command: "Shell", Attached: m.Attached})
		}
	}
	return items, nil
}
func (c *Client) EndPersistentSession(ctx context.Context, name string) error {
	if !sessionwire.ValidName(name) {
		return errors.New("invalid session name")
	}
	c.agentMu.Lock()
	defer c.agentMu.Unlock()
	path := c.agentPath
	if path == "" {
		return errors.New("Mirage session service is not connected")
	}
	out, err := execCaptured(ctx, c.client, posix(path+" kill "+shellQuote(name)), nil)
	if err != nil {
		return fmt.Errorf("could not end remote session: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
