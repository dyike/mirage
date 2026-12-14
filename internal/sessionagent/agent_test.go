//go:build (linux && !android) || (darwin && !ios)

package sessionagent

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dyike/mirage/pkg/protocol/sessionwire"
)

func TestDetachedShellReconnectAndEnd(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "mirage-agent-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	exe := filepath.Join(dir, "agent")
	build := exec.Command("go", "build", "-o", exe, "../../cmd/mirage-session")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	env := append(os.Environ(), "HOME="+dir, "SHELL=/bin/sh")
	run := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command(exe, args...)
		cmd.Env = env
		out, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("%v: %v %s", args, e, out)
		}
		return out
	}
	t.Cleanup(func() {
		for _, name := range []string{"work", "other"} {
			cmd := exec.Command(exe, "kill", name)
			cmd.Env = env
			_ = cmd.Run()
		}
	})
	attach := func(name string) (*exec.Cmd, io.WriteCloser, <-chan sessionwire.Message) {
		t.Helper()
		cmd := exec.Command(exe, "attach", name, "80", "24")
		cmd.Env = env
		stdin, _ := cmd.StdinPipe()
		stdout, _ := cmd.StdoutPipe()
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		frames := make(chan sessionwire.Message, 100)
		go func() {
			defer close(frames)
			for {
				m, e := sessionwire.Read(stdout)
				if e != nil {
					return
				}
				frames <- m
			}
		}()
		return cmd, stdin, frames
	}
	wait := func(frames <-chan sessionwire.Message, contains string) sessionwire.Message {
		t.Helper()
		timer := time.NewTimer(8 * time.Second)
		defer timer.Stop()
		for {
			select {
			case m, ok := <-frames:
				if !ok {
					t.Fatal("agent output closed")
				}
				if strings.Contains(string(m.Data), contains) {
					return m
				}
			case <-timer.C:
				t.Fatalf("timeout waiting for %q", contains)
			}
		}
	}
	send := func(w io.Writer, text string) {
		t.Helper()
		if err := sessionwire.Write(w, sessionwire.Message{Type: "input", Data: []byte(text)}); err != nil {
			t.Fatal(err)
		}
	}
	first, input, frames := attach("work")
	wait(frames, "")
	send(input, "export RESTORE=retained; COUNT=1; printf 'ready:%s\\n' \"$RESTORE\"\r")
	wait(frames, "ready:retained")
	var before []sessionwire.Message
	if err := json.Unmarshal(run("list"), &before); err != nil || len(before) != 1 {
		t.Fatalf("list: %+v %v", before, err)
	}
	pid := before[0].PID
	send(input, "(sleep 0.2; printf 'background-%s\\n' complete) & printf 'scheduled-%s\\n' yes\r")
	wait(frames, "scheduled-yes")
	input.Close()
	if err := first.Wait(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	second, input2, frames2 := attach("work")
	defer input2.Close()
	wait(frames2, "background-complete")
	send(input2, "printf 'restored:%s:%s\\n' \"$RESTORE\" \"$COUNT\"\r")
	wait(frames2, "restored:retained:1")
	var after []sessionwire.Message
	json.Unmarshal(run("list"), &after)
	if len(after) != 1 || after[0].PID != pid {
		t.Fatalf("reconnect replaced process: %+v", after)
	}
	if err := sessionwire.Write(input2, sessionwire.Message{Type: "resize", Columns: 100, Rows: 30}); err != nil {
		t.Fatal(err)
	}
	for m := range frames2 {
		if m.Columns == 100 && m.Rows == 30 {
			break
		}
	}
	send(input2, "stty size\r")
	wait(frames2, "30 100")
	other, input3, frames3 := attach("other")
	wait(frames3, "")
	send(input3, "printf 'isolated:%s:end\\n' \"$RESTORE\"\r")
	wait(frames3, "isolated::end")
	run("kill", "work")
	input2.Close()
	_ = second.Wait()
	send(input3, "printf 'still-%s\\n' alive\r")
	wait(frames3, "still-alive")
	run("kill", "other")
	input3.Close()
	_ = other.Wait()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var items []sessionwire.Message
		json.Unmarshal(run("list"), &items)
		if len(items) == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("ended sessions remained listed")
}
