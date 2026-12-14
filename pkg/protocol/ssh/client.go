// Package ssh implements interactive SSH transport independently of the UI.
package ssh

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/dyike/mirage/pkg/protocol/sessionwire"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	cryptossh "golang.org/x/crypto/ssh"
)

type Dialer interface {
	DialContext(context.Context, string, string) (net.Conn, error)
}
type Config struct {
	PersistentSession                                           string
	Snapshot                                                    func(sessionwire.Message) error
	User, Password                                              string
	AuthMethod, KerberosPrincipal, KerberosConfig, KerberosHost string
	PrivateKey                                                  []byte
	HostKey                                                     string
	ConfirmHostKey                                              func(context.Context, string) bool
	Dialer                                                      Dialer
	Output                                                      io.Writer
	Columns, Rows                                               int
}

type Client struct {
	client               *cryptossh.Client
	agentMu              sync.Mutex
	agentPath, agentName string
	agentDone            chan error
	shell                *cryptossh.Session
	Input                io.WriteCloser
}

func Address(host string) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return "", errors.New("SSH host is required")
	}
	if _, _, err := net.SplitHostPort(host); err == nil {
		return host, nil
	}
	if strings.Contains(host, ":") && net.ParseIP(strings.Trim(host, "[]")) == nil {
		return "", fmt.Errorf("invalid SSH address: %s", host)
	}
	return net.JoinHostPort(strings.Trim(host, "[]"), "22"), nil
}

func Dial(ctx context.Context, host string, cfg Config) (*Client, error) {
	if cfg.PersistentSession != "" {
		if err := ValidateSessionName(cfg.PersistentSession); err != nil {
			return nil, err
		}
	}
	addr, err := Address(host)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.User) == "" {
		return nil, errors.New("SSH username is required")
	}
	method := cfg.AuthMethod
	if method == "" {
		method = "password"
		if len(cfg.PrivateKey) > 0 {
			method = "private_key"
		}
	}
	var auth []cryptossh.AuthMethod
	switch method {
	case "kerberos":
		gss, cleanup, err := newKerberos(ctx, cfg)
		if err != nil {
			return nil, err
		}
		defer cleanup()
		target := strings.TrimSpace(cfg.KerberosHost)
		if target == "" {
			target, _, _ = net.SplitHostPort(addr)
		}
		auth = []cryptossh.AuthMethod{cryptossh.GSSAPIWithMICAuthMethod(gss, target)}
	case "password":
		auth = []cryptossh.AuthMethod{cryptossh.Password(cfg.Password)}
	case "private_key":
		if len(cfg.PrivateKey) == 0 {
			return nil, errors.New("SSH private key is required")
		}

		signer, err := cryptossh.ParsePrivateKey(cfg.PrivateKey)
		var encrypted *cryptossh.PassphraseMissingError
		if errors.As(err, &encrypted) {
			signer, err = cryptossh.ParsePrivateKeyWithPassphrase(cfg.PrivateKey, []byte(cfg.Password))
		}
		if err != nil {
			return nil, fmt.Errorf("SSH private key: %w", err)
		}
		auth = []cryptossh.AuthMethod{cryptossh.PublicKeys(signer)}
	default:
		return nil, fmt.Errorf("unsupported SSH authentication method: %s", method)
	}
	dialer := cfg.Dialer
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 20 * time.Second}
	}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			conn.Close()
		}
	}()
	// Cancellation covers handshake, host-key approval and PTY/shell setup.
	stopped := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { conn.Close(); close(stopped) })
	defer func() {
		if !stop() {
			<-stopped
		}
	}()
	cc, channels, requests, err := cryptossh.NewClientConn(conn, addr, &cryptossh.ClientConfig{
		User: cfg.User, Auth: auth,
		HostKeyCallback: func(_ string, _ net.Addr, key cryptossh.PublicKey) error {
			fingerprint := cryptossh.FingerprintSHA256(key)
			if cfg.HostKey != "" && cfg.HostKey == fingerprint {
				return nil
			}
			if cfg.ConfirmHostKey != nil && cfg.ConfirmHostKey(ctx, fingerprint) {
				return nil
			}
			return errors.New("SSH host key was not trusted")
		},
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	client := cryptossh.NewClient(cc, channels, requests)
	if cfg.PersistentSession != "" {
		persistent, err := openAgent(ctx, client, cfg)
		if err != nil {
			client.Close()
			return nil, err
		}
		success = true
		return persistent, nil
	}

	shell, err := client.NewSession()
	if err != nil {
		client.Close()
		return nil, err
	}
	input, err := shell.StdinPipe()
	if err != nil {
		client.Close()
		return nil, err
	}
	shell.Stdout, shell.Stderr = cfg.Output, cfg.Output
	if err = shell.RequestPty("xterm-256color", max(1, cfg.Rows), max(1, cfg.Columns), cryptossh.TerminalModes{cryptossh.ECHO: 1, cryptossh.TTY_OP_ISPEED: 38400, cryptossh.TTY_OP_OSPEED: 38400}); err == nil {
		err = shell.Shell()
	}
	if err != nil {
		client.Close()
		return nil, err
	}
	if ctx.Err() != nil {
		client.Close()
		return nil, ctx.Err()
	}
	success = true
	return &Client{client: client, shell: shell, Input: input}, nil
}
func (c *Client) Wait() error {
	if c.agentDone != nil {
		return <-c.agentDone
	}
	return c.shell.Wait()
}
func (c *Client) Close() error { c.agentMu.Lock(); defer c.agentMu.Unlock(); return c.client.Close() }
func (c *Client) Resize(columns, rows int) error {
	if input, ok := c.Input.(*agentInput); ok {
		return input.send(sessionwire.Message{Type: "resize", Columns: max(1, min(sessionwire.MaxColumns, columns)), Rows: max(1, min(sessionwire.MaxRows, rows))})
	}
	return c.shell.WindowChange(max(1, rows), max(1, columns))
}

// UploadTempFile writes data to a private temporary file on the remote host
// using a short-lived SSH exec channel and returns the remote path.
func (c *Client) UploadTempFile(ctx context.Context, ext string, data []byte) (string, error) {
	if c == nil || c.client == nil {
		return "", errors.New("SSH connection is not ready")
	}
	if len(data) == 0 {
		return "", errors.New("clipboard image is empty")
	}
	cleanExt := sanitizeTempExt(ext)
	var suffix [4]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	remotePath := fmt.Sprintf("/tmp/mirage-paste-%s-%s%s", time.Now().Format("20060102-150405"), hex.EncodeToString(suffix[:]), cleanExt)

	s, err := c.client.NewSession()
	if err != nil {
		return "", err
	}
	defer s.Close()

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = s.Close()
		case <-done:
		}
	}()
	defer close(done)

	s.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	s.Stderr = &stderr
	cmd := fmt.Sprintf("umask 077 && cat > '%s'", remotePath)
	if err := s.Run(cmd); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("remote write failed: %s", msg)
		}
		return "", err
	}
	return remotePath, nil
}

func sanitizeTempExt(ext string) string {
	ext = strings.TrimSpace(ext)
	if ext == "" || ext[0] != '.' || len(ext) > 10 {
		return ".png"
	}
	for i := 1; i < len(ext); i++ {
		ch := ext[i]
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')) {
			return ".png"
		}
	}
	return strings.ToLower(ext)
}
