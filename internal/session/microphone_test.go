package session

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestMacMicrophoneHost(t *testing.T) {
	for _, tc := range []struct{ addr, user, want string }{
		{"mac.local:5900", "alice", "mac.local"}, {"[fd00::1]:5901", "alice", "fd00::1"},
		{"-oProxyCommand=bad", "alice", ""}, {"user@mac", "alice", ""}, {"mac", "-v", ""},
	} {
		if got := macMicrophoneHost(tc.addr, tc.user); got != tc.want {
			t.Errorf("host(%q,%q)=%q", tc.addr, tc.user, got)
		}
	}
}

func TestMacMicrophoneSSHPipeline(t *testing.T) {
	if !desktopMicrophone {
		t.Skip("desktop audio helpers")
	}
	dir := t.TempDir()
	capture := "parec"
	if runtime.GOOS == "darwin" {
		capture = "sox"
	}
	for name, script := range map[string]string{
		capture: "printf '\\001\\002\\003\\004'\nexec sleep 30",
		"ssh": `printf '%s\n' "$@" > "$MIC_TEST_DIR/args"
exec cat > "$MIC_TEST_DIR/pcm"`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("MIC_TEST_DIR", dir)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- streamMacMicrophone(ctx, "studio.local", "alice") }()
	for {
		b, _ := os.ReadFile(filepath.Join(dir, "pcm"))
		if bytes.Equal(b, []byte{1, 2, 3, 4}) {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("early exit: %v", err)
		case <-ctx.Done():
			t.Fatal("no microphone data")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("microphone subprocess did not stop")
	}
	args, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"BatchMode=yes\n", "StrictHostKeyChecking=yes\n", "-l\nalice\n--\nstudio.local\n", "-t coreaudio 'BlackHole 2ch'"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("missing SSH argument %q", want)
		}
	}
}
