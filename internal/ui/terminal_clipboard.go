package ui

import (
	"context"
	"io"
	"time"

	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/mirage/internal/clip"
	"github.com/dyike/mirage/internal/systemclipboard"
)

// Read native clipboard so both text and images work across iOS and desktop
// without holding the UI loop (iOS UIPasteboard reads may prompt).
func (t *terminalView) requestNativePaste() {
	if t.pastePending || t.session.sshEnded != "" {
		return
	}
	t.pastePending = true
	term := t.terminal
	go func() {
		content, err := systemclipboard.Read()
		if err == nil && content.MIME == clip.PNG && len(content.Data) > 0 {
			uploader, ok := term.(interface {
				UploadTempFile(context.Context, string, []byte) (string, error)
			})
			if !ok {
				core.Update(func() {
					t.pastePending = false
					t.session.notice = "Clipboard image upload is unavailable in this SSH session."
				})
				return
			}
			core.Update(func() {
				a := t.session.a
				if a != nil && a.hasSSHTab(t.session) && t.session.sshEnded == "" {
					t.session.notice = "Uploading clipboard image…"
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			remotePath, uploadErr := uploader.UploadTempFile(ctx, ".png", content.Data)
			cancel()
			core.Update(func() {
				t.pastePending = false
				a := t.session.a
				if a == nil || !a.hasSSHTab(t.session) || t.session.sshEnded != "" {
					return
				}
				if uploadErr != nil {
					t.session.notice = "Couldn't upload clipboard image: " + uploadErr.Error()
					return
				}
				msg := "Image uploaded: " + remotePath
				t.session.notice = msg
				t.acceptPaste([]byte(remotePath))
				go func() {
					time.Sleep(4 * time.Second)
					core.Update(func() {
						if t.session.notice == msg {
							t.session.notice = ""
						}
					})
				}()
			})
			return
		}
		core.Update(func() {
			t.pastePending = false
			a := t.session.a
			if a == nil || !a.hasSSHTab(t.session) || t.session.sshEnded != "" {
				return
			}
			if err != nil || content.MIME != clip.Text {
				t.session.notice = "Clipboard is empty or unsupported. Copy text or an image and try again."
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
