package session

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/mirage/internal/connection"
	cryptossh "golang.org/x/crypto/ssh"
)

type sshFixture struct {
	address, fingerprint string
	sizes                chan [2]uint32
	input                chan string
}

func newSSHFixture(t *testing.T, public cryptossh.PublicKey) sshFixture {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	host, err := cryptossh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	config := &cryptossh.ServerConfig{
		PasswordCallback: func(meta cryptossh.ConnMetadata, pw []byte) (*cryptossh.Permissions, error) {
			if meta.User() == "tester" && string(pw) == "secret" {
				return nil, nil
			}
			return nil, fmt.Errorf("bad login")
		},
		PublicKeyCallback: func(meta cryptossh.ConnMetadata, key cryptossh.PublicKey) (*cryptossh.Permissions, error) {
			if public != nil && string(key.Marshal()) == string(public.Marshal()) {
				return nil, nil
			}
			return nil, fmt.Errorf("bad key")
		},
	}
	config.AddHostKey(host)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fixture := sshFixture{listener.Addr().String(), cryptossh.FingerprintSHA256(host.PublicKey()), make(chan [2]uint32, 10), make(chan string, 100)}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var sockets []net.Conn
	t.Cleanup(func() {
		listener.Close()
		mu.Lock()
		for _, c := range sockets {
			c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			sockets = append(sockets, conn)
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				server, channels, requests, err := cryptossh.NewServerConn(conn, config)
				if err != nil {
					return
				}
				defer server.Close()
				go cryptossh.DiscardRequests(requests)
				for incoming := range channels {
					if incoming.ChannelType() != "session" {
						incoming.Reject(cryptossh.UnknownChannelType, "unsupported")
						continue
					}
					channel, requests, err := incoming.Accept()
					if err != nil {
						return
					}
					wg.Add(1)
					go func() {
						defer wg.Done()
						defer channel.Close()
						for req := range requests {
							switch req.Type {
							case "pty-req":
								var p struct {
									Term                         string
									Columns, Rows, Width, Height uint32
									Modes                        string
								}
								_ = cryptossh.Unmarshal(req.Payload, &p)
								fixture.sizes <- [2]uint32{p.Columns, p.Rows}
								req.Reply(true, nil)
							case "window-change":
								var p struct{ Columns, Rows, Width, Height uint32 }
								_ = cryptossh.Unmarshal(req.Payload, &p)
								fixture.sizes <- [2]uint32{p.Columns, p.Rows}
								if req.WantReply {
									req.Reply(true, nil)
								}
							case "shell":
								req.Reply(true, nil)
								wg.Add(1)
								go func() {
									defer wg.Done()
									io.WriteString(channel, "\x1b[31mReady 中文\x1b[0m\r\n$ ")
									buf := make([]byte, 4096)
									for {
										n, err := channel.Read(buf)
										if n > 0 {
											fixture.input <- string(buf[:n])
											channel.Write(buf[:n])
										}
										if err != nil {
											return
										}
									}
								}()
							default:
								req.Reply(false, nil)
							}
						}
					}()
				}
			}()
		}
	}()
	return fixture
}

func eventually(t *testing.T, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition did not become true")
}

type routedSSHDialer struct{ target, requested string }

func (d *routedSSHDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d.requested = address
	return (&net.Dialer{}).DialContext(ctx, network, d.target)
}

func TestTerminalPasswordPTYInputResizeAndClose(t *testing.T) {
	f := newSSHFixture(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	dialer := &routedSSHDialer{target: f.address}
	term, err := DialTerminal(ctx, connection.Profile{Host: "internal.example", User: "tester", SSHHostKey: f.fingerprint, SSHAuth: connection.SSHAuthPassword, SSHKeyFile: "/unused/stale/private-key"}, "secret", TerminalOptions{Dialer: dialer})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	if dialer.requested != "internal.example:22" {
		t.Fatal("SSH bypassed injected tunnel dialer")
	}
	if size := <-f.sizes; size != [2]uint32{80, 24} {
		t.Fatal(size)
	}
	eventually(t, func() bool {
		term.Mu.Lock()
		defer term.Mu.Unlock()
		return strings.Contains(term.Emulator.String(), "Ready 中文")
	})
	if !term.Text("echo hi\r", false) || !term.Key(uv.KeyPressEvent{Code: 'c', Mod: uv.ModCtrl}) {
		t.Fatal("input rejected")
	}
	got := ""
	eventually(t, func() bool {
		select {
		case s := <-f.input:
			got += s
		default:
		}
		return got == "echo hi\r\x03"
	})
	term.Write([]byte("\x1b[?2004h"))
	term.Text("pasted", true)
	paste := ""
	eventually(t, func() bool {
		select {
		case chunk := <-f.input:
			paste += chunk
		default:
		}
		return strings.Contains(paste, "\x1b[200~pasted\x1b[201~")
	})
	term.Write([]byte("\x1b[?1049hfullscreen"))
	term.Mu.Lock()
	alternate := term.Emulator.IsAltScreen()
	term.Mu.Unlock()
	if !alternate {
		t.Fatal("alternate terminal screen not entered")
	}
	term.Write([]byte("\x1b[?1049l"))
	term.Write([]byte("\x1b[?1000h\x1b[?1006h"))
	var frame TerminalFrame
	term.SyncScreen(0, 80, 24, &frame)
	if !frame.Mouse {
		t.Fatal("mouse mode not published")
	}
	term.Mouse(uv.MouseClickEvent{X: 2, Y: 3, Button: uv.MouseLeft})
	mouse := ""
	eventually(t, func() bool {
		select {
		case chunk := <-f.input:
			mouse += chunk
		default:
		}
		return strings.Contains(mouse, "\x1b[<0;3;4M")
	})
	term.Write([]byte("\x1b[?1000l"))
	term.SyncScreen(0, 80, 24, &frame)
	if frame.Mouse {
		t.Fatal("disabled mouse mode retained")
	}
	term.Resize(120, 40)
	select {
	case size := <-f.sizes:
		if size != [2]uint32{120, 40} {
			t.Fatal(size)
		}
	case <-ctx.Done():
		t.Fatal("no resize")
	}
	done := make(chan struct{})
	go func() { term.Wait(); close(done) }()
	term.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("close did not release Wait")
	}
	if term.Text("late", false) {
		t.Fatal("closed terminal accepted input")
	}
}
func TestTerminalEncryptedPrivateKeyAndTrust(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := cryptossh.NewSignerFromKey(private)
	block, err := cryptossh.MarshalPrivateKeyWithPassphrase(private, "test", []byte("passphrase"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "id_ed25519")
	if err = os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	f := newSSHFixture(t, signer.PublicKey())
	p := connection.Profile{Host: f.address, User: "tester", SSHKeyFile: path}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	confirmed := false
	term, err := DialTerminal(ctx, p, "passphrase", TerminalOptions{ConfirmHostKey: func(_ context.Context, fp string) bool { confirmed = fp == f.fingerprint; return confirmed }})
	if err != nil {
		t.Fatal(err)
	}
	term.Close()
	if !confirmed {
		t.Fatal("host key was not checked")
	}
	if term, err := DialTerminal(ctx, p, "wrong", TerminalOptions{}); err == nil {
		term.Close()
		t.Fatal("wrong passphrase accepted")
	}
	p.SSHKeyFile = ""
	p.SSHHostKey = "SHA256:changed"
	if term, err := DialTerminal(ctx, p, "secret", TerminalOptions{}); err == nil {
		term.Close()
		t.Fatal("changed host key accepted without approval")
	}
	p.SSHHostKey = f.fingerprint
	if term, err := DialTerminal(ctx, p, "wrong", TerminalOptions{}); err == nil {
		term.Close()
		t.Fatal("wrong password accepted")
	}
}
func TestTerminalCancellationDuringHandshake(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, e := l.Accept()
		if e == nil {
			defer c.Close()
			io.Copy(io.Discard, c)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = DialTerminal(ctx, connection.Profile{Host: l.Addr().String(), User: "tester"}, "", TerminalOptions{})
	if err == nil {
		t.Fatal("handshake unexpectedly succeeded")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancellation leaked socket")
	}
}

func TestTerminalSoftwareAndHardwareReturnMatch(t *testing.T) {
	f := newSSHFixture(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	term, err := DialTerminal(ctx, connection.Profile{Host: f.address, User: "tester", SSHHostKey: f.fingerprint}, "secret", TerminalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	for _, input := range []string{"ios\n", "ime\r", "combined\r\n", "中文\nnext\n"} {
		if !term.Text(input, false) {
			t.Fatal("text rejected")
		}
	}
	if !term.Key(uv.KeyPressEvent{Code: uv.KeyEnter}) || !term.Text("!", false) {
		t.Fatal("key rejected")
	}
	got := ""
	eventually(t, func() bool {
		select {
		case s := <-f.input:
			got += s
		default:
		}
		return strings.Contains(got, "!")
	})
	if want := "ios\rime\rcombined\r中文\rnext\r\r!"; got != want {
		t.Fatalf("return bytes: got %q want %q", got, want)
	}
	term.Write([]byte("\x1b[?2004h"))
	term.Text("paste\nsecond", true)
	got = ""
	eventually(t, func() bool {
		select {
		case s := <-f.input:
			got += s
		default:
		}
		return strings.Contains(got, "\x1b[201~")
	})
	if got != "\x1b[200~paste\nsecond\x1b[201~" {
		t.Fatalf("paste changed: %q", got)
	}
}

func TestTerminalPersistenceDoesNotFallBackToShell(t *testing.T) {
	f := newSSHFixture(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	term, err := DialTerminal(ctx, connection.Profile{Host: f.address, User: "tester", SSHHostKey: f.fingerprint, SSHKeepSession: true, SSHSession: "work"}, "secret", TerminalOptions{})
	if term != nil {
		term.Close()
		t.Fatal("opened a shell without persistence")
	}
	if err == nil || !strings.Contains(err.Error(), "Mac/Linux") {
		t.Fatalf("missing actionable error: %v", err)
	}
}

func TestTerminalReportsTitleAndDirectory(t *testing.T) {
	f := newSSHFixture(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	term, err := DialTerminal(ctx, connection.Profile{Host: f.address, User: "tester", SSHHostKey: f.fingerprint}, "secret", TerminalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	term.Write([]byte("\x1b]2;Editing Mirage\x07\x1b]7;file://host/home/me/mirage\x07"))
	title, dir := term.Details()
	if title != "Editing Mirage" || dir != "file://host/home/me/mirage" {
		t.Fatalf("metadata: %q %q", title, dir)
	}
}

func TestTerminalAnimatedTitleLeavesPromptIntact(t *testing.T) {
	f := newSSHFixture(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	term, err := DialTerminal(ctx, connection.Profile{Host: f.address, User: "tester", SSHHostKey: f.fingerprint}, "secret", TerminalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	eventually(t, func() bool {
		term.Mu.Lock()
		defer term.Mu.Unlock()
		return strings.Contains(term.Emulator.String(), "$") && term.Emulator.CursorPosition().X == 2
	})
	term.Mu.Lock()
	screen, cursor := term.Emulator.String(), term.Emulator.CursorPosition()
	term.Mu.Unlock()
	for _, spinner := range []string{"⠋", "⠜", "⠹"} {
		title := spinner + " 检查键盘是否还需修改 | mirage"
		// Split even within 需 (E9 9C 80), as SSH can break at any byte.
		for _, b := range []byte("\x1b]0;" + title + "\x07") {
			term.Write([]byte{b})
		}
		gotTitle, _ := term.Details()
		term.Mu.Lock()
		gotScreen, gotCursor := term.Emulator.String(), term.Emulator.CursorPosition()
		term.Mu.Unlock()
		if gotTitle != title || gotScreen != screen || gotCursor != cursor {
			t.Fatalf("title %q, cursor %v, screen %q", gotTitle, gotCursor, gotScreen)
		}
	}
}
