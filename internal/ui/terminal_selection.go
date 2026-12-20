package ui

import (
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/core"
	"strings"
)

func (t *terminalView) selectAll() {
	t.pasteOnly, t.menuAtCursor = false, false
	t.anchor, t.caret = 0, len(t.frame.Cells)-1
	t.selected, t.menuAtEnd = len(t.frame.Cells) > 0, false
}

// Include a wide character when either of its columns is selected.
func terminalSelectionText(cells []uv.Cell, cols, lo, hi int) string {
	return terminalSelectionLines(cells, cols, lo, hi, nil)
}
func terminalSelectionLines(cells []uv.Cell, cols, lo, hi int, continued []bool) string {
	if cols <= 0 || len(cells) == 0 {
		return ""
	}
	lo = max(0, lo)
	hi = min(len(cells)-1, hi)
	var out strings.Builder
	for y := lo / cols; y <= hi/cols; y++ {
		var row strings.Builder
		for x := 0; x < cols && y*cols+x < len(cells); x++ {
			at := y*cols + x
			c := cells[at]
			if c.Width <= 0 || at+c.Width-1 < lo || at > hi {
				continue
			}
			if c.Content == "" {
				row.WriteByte(' ')
			} else {
				row.WriteString(c.Content)
			}
		}
		if y > lo/cols && !(y < len(continued) && continued[y]) {
			out.WriteByte('\n')
		}
		if y < hi/cols && y+1 < len(continued) && continued[y+1] {
			out.WriteString(row.String())
		} else {
			out.WriteString(strings.TrimRight(row.String(), " "))
		}
	}
	return out.String()
}
func (t *terminalView) handleTerminalPointer(gtx core.C, e pointer.Event, cw, ch int) {
	if e.Kind == pointer.Press {
		gtx.Execute(key.FocusCmd{Tag: t})
		t.caretEpoch = gtx.Now
	}
	if e.Source == pointer.Touch {
		t.handleTerminalTouch(gtx, e, cw, ch)
		return
	}
	if e.Kind == pointer.Press {
		t.pressedImage = ""
		if e.Buttons == pointer.ButtonPrimary && e.Modifiers == 0 && t.session.sshEnded == "" {
			t.pressedImage = t.imageAt(e.Position, cw, ch)
		}
	}
	if t.pressedImage == "" && t.session.sshEnded == "" && t.frame.Mouse && !e.Modifiers.Contain(key.ModShift) && !t.selecting {
		t.reportTerminalMouse(e, cw, ch)
		return
	}
	cols, rows := t.frame.Columns, t.frame.Rows
	idx := min(max(0, int(e.Position.Y)/ch), max(0, rows-1))*cols + min(max(0, int(e.Position.X)/cw), max(0, cols-1))
	switch e.Kind {
	case pointer.Press:
		if e.Source == pointer.Mouse && e.Buttons.Contain(pointer.ButtonPrimary) {
			t.pasteOnly, t.menuAtCursor = false, false
			t.anchor, t.caret = idx, idx
			t.selecting = true
			t.selected = false
			gtx.Execute(pointer.GrabCmd{Tag: t, ID: e.PointerID})
		}
	case pointer.Drag:
		if t.selecting {
			t.caret = idx
			t.menuAtEnd = t.caret > t.anchor
			t.selected = t.caret != t.anchor
			if t.selected {
				t.pressedImage = ""
			}
		}
	case pointer.Release, pointer.Cancel:
		if e.Kind == pointer.Release && t.pressedImage != "" && t.pressedImage == t.imageAt(e.Position, cw, ch) {
			t.session.openImagePreview(t.pressedImage)
		}
		t.pressedImage = ""
		t.selecting = false
	case pointer.Scroll:
		t.scrollRemainder += e.Scroll.Y / float32(ch)
		delta := int(t.scrollRemainder)
		t.scrollRemainder -= float32(delta)
		t.scroll = max(0, t.scroll-delta)
	}
}

func (t *terminalView) reportTerminalMouse(e pointer.Event, cw, ch int) {
	m := uv.Mouse{X: max(0, int(e.Position.X)/cw), Y: max(0, int(e.Position.Y)/ch), Button: uv.MouseLeft}
	if e.Buttons.Contain(pointer.ButtonSecondary) {
		m.Button = uv.MouseRight
	}
	if e.Buttons.Contain(pointer.ButtonTertiary) {
		m.Button = uv.MouseMiddle
	}
	if e.Modifiers.Contain(key.ModCtrl) {
		m.Mod |= uv.ModCtrl
	}
	if e.Modifiers.Contain(key.ModAlt) {
		m.Mod |= uv.ModAlt
	}
	switch e.Kind {
	case pointer.Press:
		t.mouseButton = m.Button
		t.send(t.terminal.Mouse(uv.MouseClickEvent(m)))
	case pointer.Release:
		m.Button = t.mouseButton
		t.send(t.terminal.Mouse(uv.MouseReleaseEvent(m)))
	case pointer.Drag:
		t.send(t.terminal.Mouse(uv.MouseMotionEvent(m)))
	case pointer.Scroll:
		t.scrollRemainder += e.Scroll.Y / float32(ch)
		delta := int(t.scrollRemainder)
		t.scrollRemainder -= float32(delta)
		m.Button = uv.MouseWheelDown
		if delta < 0 {
			m.Button = uv.MouseWheelUp
			delta = -delta
		}
		for range min(delta, 100) {
			t.send(t.terminal.Mouse(uv.MouseWheelEvent(m)))
		}
	}
}
