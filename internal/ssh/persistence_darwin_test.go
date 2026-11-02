//go:build darwin && !ios

package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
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

// Exercise real tmux processes through the production SSH transport, with an
// isolated socket. Disconnecting the SSH client kills only the attached client.
func TestPersistentSSHReconnectPreservesShell(t *testing.T) {
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux unavailable")
	}
	dir := t.TempDir()
	socket := fmt.Sprintf("mirage-test-%d-%d", os.Getpid(), time.Now().UnixNano())
	wrapper := "#!/bin/sh\nexec '" + tmux + "' -L '" + socket + "' -f /dev/null \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { exec.Command(tmux, "-L", socket, "kill-server").Run() })
	env := append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TERM=xterm-256color", "SHELL=/bin/sh")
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
	panePID := func(name string) string {
		b, err := exec.Command(tmux, "-L", socket, "list-panes", "-t", name, "-F", "#{pane_pid}").Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	first, out := dial("first")
	wait(func() bool { return panePID("first") != "" })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	infos, err := first.PersistentSessions(ctx)
	cancel()
	if err != nil || len(infos) != 1 || infos[0].Name != "first" || infos[0].Command == "" || infos[0].Directory == "" || !infos[0].Attached {
		t.Fatalf("live session metadata: %+v, %v", infos, err)
	}
	pid := panePID("first")
	io.WriteString(first.Input, "export MIRAGE_RESTORE_TOKEN=retained_value\rprintf 'ready:%s\\n' \"$MIRAGE_RESTORE_TOKEN\"\r")
	wait(func() bool { return out.contains("ready:retained_value") })
	first.Close()
	second, out2 := dial("first")
	io.WriteString(second.Input, "printf 'restored:%s\\n' \"$MIRAGE_RESTORE_TOKEN\"\r")
	wait(func() bool { return out2.contains("restored:retained_value") })
	if panePID("first") != pid {
		t.Fatal("reconnect created a new shell")
	}
	other, out3 := dial("other")
	io.WriteString(other.Input, "printf 'isolated:%s:end\\n' \"$MIRAGE_RESTORE_TOKEN\"\r")
	wait(func() bool { return out3.contains("isolated::end") })
	if panePID("other") == pid {
		t.Fatal("named sessions share a shell")
	}
	second.Close()
	other.Close()
	ln.Close()
}
