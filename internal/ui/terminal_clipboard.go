package ui

import (
	"io"

	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/mirage/internal/clip"
	"github.com/dyike/mirage/internal/systemclipboard"
)

// Avoid Gio's iOS text clipboard path, which releases a nil NSString when
// UIPasteboard has no text. Native reads may prompt, so never hold the UI loop.
func (t *terminalView) requestNativePaste() {
	if t.pastePending || t.session.sshEnded != "" {
		return
	}
	t.pastePending = true
	go func() {
		content, err := systemclipboard.Read()
		core.Update(func() {
			t.pastePending = false
			a := t.session.a
			if a == nil || !a.hasSSHTab(t.session) || t.session.sshEnded != "" {
				return
			}
			if err != nil || content.MIME != clip.Text {
				t.session.notice = "Clipboard text is unavailable. Copy text and try again."
				return
			}
			t.acceptPaste(content.Data)
		})
	}()
}

func (t *terminalView) readPasteEvent(ev transfer.DataEvent) {
	if ev.Open == nil {
		return
	}
	r := ev.Open()
	if r == nil {
		return
	}
	defer r.Close()
	if t.session.sshEnded != "" {
		return
	}
	data, err := io.ReadAll(io.LimitReader(r, clip.MaxText+1))
	if err != nil {
		t.session.notice = "Couldn't read clipboard text. Please try again."
		return
	}
	t.acceptPaste(data)
}

func (t *terminalView) acceptPaste(data []byte) {
	if t.session.sshEnded != "" || len(data) == 0 {
		return
	}
	if len(data) > clip.MaxText {
		t.session.notice = "Clipboard text exceeds 1 MiB. Paste a smaller selection."
		return
	}
	t.send(t.terminal.Text(string(data), true))
}
