package ui

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/mirage/pkg/clip"
	"github.com/dyike/mirage/pkg/systemclipboard"
)

// Read native clipboard so both text and images work across iOS and desktop
// without holding the UI loop (iOS UIPasteboard reads may prompt).
func (t *terminalView) requestNativePaste() {
	if t.pastePending || t.session.sshEnded != "" {
		return
	}
	t.pastePending = true
	term := t.terminal
	read := t.readClipboard
	if read == nil {
		read = systemclipboard.ReadForPaste
	}
	go func() {
		items, err := read()
		if err == nil && len(items) > 0 && items[0].MIME == clip.PNG && len(items[0].Data) > 0 {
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
			uploadingMsg := "Uploading clipboard image…"
			if len(items) > 1 {
				uploadingMsg = "Uploading clipboard images…"
			}
			core.Update(func() {
				a := t.session.a
				if a != nil && a.hasSSHTab(t.session) && t.session.sshEnded == "" {
					t.session.notice = uploadingMsg
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			remotePaths := make([]string, 0, len(items))
			var uploadErr error
			for _, item := range items {
				if item.MIME != clip.PNG || len(item.Data) == 0 {
					continue
				}
				remotePath, err := uploader.UploadTempFile(ctx, ".png", item.Data)
				if err != nil {
					uploadErr = err
					break
				}
				remotePaths = append(remotePaths, remotePath)
			}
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
				msg := "Image uploaded: " + remotePaths[0]
				if len(remotePaths) > 1 {
					msg = fmt.Sprintf("%d images uploaded", len(remotePaths))
				}
				t.session.notice = msg
				t.acceptPaste([]byte(strings.Join(remotePaths, " ")))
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
			if err != nil || len(items) == 0 || items[0].MIME != clip.Text || len(items[0].Data) == 0 {
				t.session.notice = "Clipboard is empty or unsupported. Copy text or an image and try again."
				return
			}
			if strings.HasPrefix(t.session.notice, "Clipboard ") || strings.HasPrefix(t.session.notice, "Couldn't ") {
				t.session.notice = ""
			}
			t.acceptPaste(items[0].Data)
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
	text := string(data)
	if t.session.a != nil && !t.session.a.desktop {
		text = singleLinePaste(text)
	}
	if text != "" {
		t.send(t.terminal.Text(text, true))
	}
}

const pasteLineBreaks = "\r\n\u0085\u2028\u2029"

// Keep command spacing intact except for indentation around line breaks.
// In particular, a trailing clipboard newline must not submit a command.
func singleLinePaste(text string) string {
	if !strings.ContainsAny(text, pasteLineBreaks) {
		return text
	}
	var out strings.Builder
	for {
		i := strings.IndexAny(text, pasteLineBreaks)
		if i < 0 {
			out.WriteString(text)
			return out.String()
		}
		out.WriteString(strings.TrimRight(text[:i], " \t"))
		text = strings.TrimLeft(text[i:], pasteLineBreaks+" \t")
		if out.Len() > 0 && text != "" {
			out.WriteByte(' ')
		}
	}
}
