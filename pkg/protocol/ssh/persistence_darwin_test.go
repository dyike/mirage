//go:build darwin && !ios

package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"github.com/dyike/mirage/pkg/protocol/sessionwire"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	cryptossh "golang.org/x/crypto/ssh"
)

type lockedOutput struct {
	sync.Mutex
	text strings.Builder
}

func (b *lockedOutput) Write(p []byte) (int, error) {
	b.Lock()
	defer b.Unlock()
	return b.text.Write(p)
}
func (b *lockedOutput) contains(s string) bool {
	b.Lock()
	defer b.Unlock()
	return strings.Contains(b.text.String(), s)
}

// Exercise the bundled helper through the production SSH upload and transport.
// The fixture executes commands as this user in an isolated HOME; no tmux.
func TestPersistentSSHReconnectPreservesShell(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "mirage-ssh-agent-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	env := append(os.Environ(), "HOME="+dir, "TERM=xterm-256color", "SHELL=/bin/sh")
	t.Cleanup(func() {
		helpers, _ := filepath.Glob(filepath.Join(dir, ".mirage/bin/session-*"))
		for _, helper := range helpers {
			for _, name := range []string{"first", "other"} {
				cmd := exec.Command(helper, "kill", name)
				cmd.Env = env
				_ = cmd.Run()
			}
		}
	})

	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := cryptossh.NewSignerFromKey(key)
	cfg := &cryptossh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var wg sync.WaitGroup
	t.Cleanup(wg.Wait)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer conn.Close()
				server, chans, reqs, err := cryptossh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				defer server.Close()
				go cryptossh.DiscardRequests(reqs)
				for nc := range chans {
					ch, requests, err := nc.Accept()
					if err != nil {
						continue
					}
					go func() {
						defer ch.Close()
						pty := false
						for req := range requests {
							if req.Type == "pty-req" {
								pty = true
								req.Reply(true, nil)
								continue
							}
							if req.Type == "window-change" {
								req.Reply(true, nil)
								continue
							}
							if req.Type != "exec" {
								req.Reply(false, nil)
								continue
							}
							var payload struct{ Command string }
							cryptossh.Unmarshal(req.Payload, &payload)
							cmd := exec.Command("/bin/sh", "-c", payload.Command)
							if pty {
								cmd = exec.Command("/usr/bin/script", "-q", "/dev/null", "/bin/sh", "-c", payload.Command)
							}
							cmd.Env = env
							cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
							stdin, _ := cmd.StdinPipe()
							cmd.Stdout, cmd.Stderr = ch, ch
							if err := cmd.Start(); err != nil {
								req.Reply(false, nil)
								return
							}
							req.Reply(true, nil)
							done := make(chan struct{})
							go func() {
								io.Copy(stdin, ch)
								stdin.Close()
								select {
								case <-done:
								default:
									if pty {
										syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
									}
								}
							}()
							err := cmd.Wait()
							close(done)
							status := uint32(0)
							if err != nil {
								status = 1
							}
							ch.SendRequest("exit-status", false, cryptossh.Marshal(struct{ Status uint32 }{status}))
							return
						}
					}()
				}
			}()
		}
	}()
	dial := func(name string) (*Client, *lockedOutput) {
		t.Helper()
		out := &lockedOutput{}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, err := Dial(ctx, ln.Addr().String(), Config{User: "tester", HostKey: cryptossh.FingerprintSHA256(signer.PublicKey()), Output: out, Columns: 80, Rows: 24, PersistentSession: name})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c, out
	}
	wait := func(fn func() bool) {
		t.Helper()
		end := time.Now().Add(5 * time.Second)
		for time.Now().Before(end) {
			if fn() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("timed out waiting for persistent shell")
	}
	panePID := func(c *Client, name string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		output, err := execCaptured(ctx, c.client, posix(c.agentPath+" list"), nil)
		if err != nil {
			return ""
		}
		var items []sessionwire.Message
		if json.Unmarshal(output, &items) != nil {
			return ""
		}
		for _, item := range items {
			if item.Name == name {
				return fmt.Sprint(item.PID)
			}
		}
		return ""
	}
	first, out := dial("first")
	wait(func() bool { return panePID(first, "first") != "" })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	infos, err := first.PersistentSessions(ctx)
	cancel()
	if err != nil || len(infos) != 1 || infos[0].Name != "first" || infos[0].Command == "" || infos[0].Directory == "" || !infos[0].Attached {
		t.Fatalf("live session metadata: %+v, %v", infos, err)
	}
	pid := panePID(first, "first")
	io.WriteString(first.Input, "export MIRAGE_RESTORE_TOKEN=retained_value\rprintf 'ready:%s\\n' \"$MIRAGE_RESTORE_TOKEN\"\r")
	wait(func() bool { return out.contains("ready:retained_value") })
	first.Close()
	second, out2 := dial("first")
	io.WriteString(second.Input, "printf 'restored:%s\\n' \"$MIRAGE_RESTORE_TOKEN\"\r")
	wait(func() bool { return out2.contains("restored:retained_value") })
	if panePID(second, "first") != pid {
		t.Fatal("reconnect created a new shell")
	}
	other, out3 := dial("other")
	io.WriteString(other.Input, "printf 'isolated:%s:end\\n' \"$MIRAGE_RESTORE_TOKEN\"\r")
	wait(func() bool { return out3.contains("isolated::end") })
	if panePID(other, "other") == pid {
		t.Fatal("named sessions share a shell")
	}
	ctx, cancel = context.WithTimeout(context.Background(), 3*time.Second)
	if err := second.EndPersistentSession(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	if err := other.EndPersistentSession(ctx, "other"); err != nil {
		t.Fatal(err)
	}
	cancel()
	second.Close()
	other.Close()
	ln.Close()
}
