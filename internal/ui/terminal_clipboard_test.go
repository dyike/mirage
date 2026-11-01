package ui

import (
	"errors"
	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/mirage/internal/clip"
	"io"
	"strings"
	"testing"
)

type pasteReader struct {
	io.Reader
	closed bool
}

func (r *pasteReader) Close() error { r.closed = true; return nil }

type failedPasteReader struct{}

func (failedPasteReader) Read([]byte) (int, error) { return 0, errors.New("clipboard unavailable") }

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
