package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/mirage/internal/clip"
	"github.com/dyike/mirage/internal/connection"
)

type pasteReader struct {
	io.Reader
	closed bool
}

func (r *pasteReader) Close() error { r.closed = true; return nil }

type failedPasteReader struct{}

func (failedPasteReader) Read([]byte) (int, error) { return 0, errors.New("clipboard unavailable") }

type uploadTerminalModel struct {
	*terminalModel
	mu      sync.Mutex
	uploads [][]byte
}

func (m *uploadTerminalModel) UploadTempFile(_ context.Context, ext string, data []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.uploads = append(m.uploads, append([]byte(nil), data...))
	return fmt.Sprintf("/tmp/mirage-paste-%d%s", len(m.uploads), ext), nil
}

func TestTerminalClipboardUnavailableAndLateResults(t *testing.T) {
	for _, tc := range []struct {
		name, text                    string
		unavailable, ended, oversized bool
	}{
		{name: "text", text: "echo 你好\n"}, {name: "empty"}, {name: "read failure", unavailable: true},
		{name: "disconnected", text: "must not send", ended: true}, {name: "too large", oversized: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := newTerminalModel(t)
			term := &terminalView{session: &sessionView{}, terminal: model}
			term.readPasteEvent(transfer.DataEvent{})
			term.readPasteEvent(transfer.DataEvent{Open: func() io.ReadCloser { return nil }})
			if tc.ended {
				term.session.sshEnded = "Disconnected"
			}
			text := tc.text
			if tc.oversized {
				text = strings.Repeat("x", clip.MaxText+1)
			}
			r := &pasteReader{Reader: strings.NewReader(text)}
			if tc.unavailable {
				r.Reader = failedPasteReader{}
			}
			term.readPasteEvent(transfer.DataEvent{Open: func() io.ReadCloser { return r }})
			if !r.closed {
				t.Fatal("clipboard reader leaked")
			}
			if tc.name == "text" {
				if len(model.text) != 1 || model.text[0] != tc.text {
					t.Fatalf("paste: %q", model.text)
				}
			} else if len(model.text) != 0 {
				t.Fatalf("unexpected paste: %q", model.text)
			}
		})
	}
}

func TestTerminalDesktopPasteShortcutsAndCtrlVPassthrough(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	model := &uploadTerminalModel{terminalModel: newTerminalModel(t)}
	model.engine.Write([]byte("hello world"))
	s := &sessionView{
		a:      a,
		conn:   connection.Profile{Proto: connection.ProtocolSSH, Host: "mac.test", User: "tester"},
		screen: newScreen(),
	}
	var currentClip []clip.Content
	term := &terminalView{
		session:        s,
		terminal:       model,
		focusRequested: true,
		readClipboard: func() ([]clip.Content, error) {
			return currentClip, nil
		},
	}
	s.terminalView = term
	a.addSSHTab(s)

	wasReduced := theme.ReducedMotion
	hw := window.OpenHeadless(window.Options{Width: 64, Height: 64, Content: core.Func(func(core.C) core.D { return core.D{} })})
	t.Cleanup(func() {
		hw.Close()
		theme.SetReducedMotion(wasReduced)
	})

	h := &appHarness{root: el.Root(a), size: image.Pt(900, 600)}
	h.frame()

	waitForPaste := func(wantCount int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			hw.Render()
			h.frame()
			if len(model.text) >= wantCount && !term.pastePending {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %d paste(s); got %q", wantCount, model.text)
	}

	// Linux/Windows Super+V uploads PNG image and pastes remote path.
	currentClip = []clip.Content{{MIME: clip.PNG, Data: []byte("png-1")}}
	h.router.Queue(key.Event{Name: "V", Modifiers: key.ModSuper, State: key.Press})
	h.frame()
	waitForPaste(1)
	if model.text[0] != "/tmp/mirage-paste-1.png" {
		t.Fatalf("Super+V pasted %q", model.text[0])
	}

	// macOS Cmd+V uploads PNG image and pastes remote path.
	currentClip = []clip.Content{{MIME: clip.PNG, Data: []byte("png-2")}}
	h.router.Queue(key.Event{Name: "V", Modifiers: key.ModCommand, State: key.Press})
	h.frame()
	waitForPaste(2)
	if model.text[1] != "/tmp/mirage-paste-2.png" {
		t.Fatalf("Cmd+V pasted %q", model.text[1])
	}

	// Ctrl+Shift+V uploads multiple copied image files and joins their remote paths.
	currentClip = []clip.Content{
		{MIME: clip.PNG, Data: []byte("png-3")},
		{MIME: clip.PNG, Data: []byte("png-4")},
	}
	h.router.Queue(key.Event{Name: "V", Modifiers: key.ModCtrl | key.ModShift, State: key.Press})
	h.frame()
	waitForPaste(3)
	if model.text[2] != "/tmp/mirage-paste-3.png /tmp/mirage-paste-4.png" {
		t.Fatalf("Ctrl+Shift+V pasted %q", model.text[2])
	}

	// Shift+Insert pastes text locally and clears stale clipboard error notices.
	s.notice = "Clipboard is empty or unsupported. Copy text or an image and try again."
	currentClip = []clip.Content{{MIME: clip.Text, Data: []byte("ls -la")}}
	h.router.Queue(key.Event{Name: key.NameInsert, Modifiers: key.ModShift, State: key.Press})
	h.frame()
	waitForPaste(4)
	if model.text[3] != "ls -la" || s.notice != "" {
		t.Fatalf("Shift+Insert pasted %q, notice=%q", model.text[3], s.notice)
	}

	// Super+A selects all locally without sending control keys to remote SSH.
	h.router.Queue(key.Event{Name: "A", Modifiers: key.ModSuper, State: key.Press})
	h.frame()
	if !term.selected || len(model.keys) != 0 {
		t.Fatalf("Super+A selected=%v, keys=%+v", term.selected, model.keys)
	}

	// Ctrl+V stays passthrough to remote PTY (for Vim block visual / shell lnext).
	h.router.Queue(key.Event{Name: "V", Modifiers: key.ModCtrl, State: key.Press})
	h.frame()
	if len(model.keys) != 1 || model.keys[0].Code != 'v' || model.keys[0].Mod != uv.ModCtrl {
		t.Fatalf("Ctrl+V keys = %+v", model.keys)
	}
	if len(model.text) != 4 || term.pastePending {
		t.Fatalf("Ctrl+V unexpectedly triggered local paste: text=%q pending=%v", model.text, term.pastePending)
	}
}
