package ui

import (
	"image"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
)

const terminalLongPress = 450 * time.Millisecond

func (t *terminalView) touchCell(p f32.Point, cw, ch int) int {
	cols, rows := t.frame.Columns, t.frame.Rows
	if cols <= 0 || rows <= 0 {
		return 0
	}
	return min(max(0, int(p.Y)/ch), rows-1)*cols + min(max(0, int(p.X)/cw), cols-1)
}
func (t *terminalView) selectionHandlePositions(cw, ch int) (image.Point, image.Point) {
	cols := max(1, t.frame.Columns)
	lo, hi := min(t.anchor, t.caret), max(t.anchor, t.caret)
	for lo > 0 && lo < len(t.frame.Cells) && t.frame.Cells[lo].Width == 0 {
		lo--
	}
	width := 1
	if hi < len(t.frame.Cells) {
		width = max(1, t.frame.Cells[hi].Width)
	}
	return image.Pt((lo%cols)*cw, (lo/cols+1)*ch), image.Pt(min(cols, hi%cols+width)*cw, (hi/cols+1)*ch)
}
func (t *terminalView) hitSelectionHandle(g core.C, p f32.Point, cw, ch int) int {
	if !t.selected || t.pasteOnly {
		return 0
	}
	a, b := t.selectionHandlePositions(cw, ch)
	radius := float32(g.Dp(unit.Dp(24)))
	distance := func(v image.Point) float32 { dx, dy := p.X-float32(v.X), p.Y-float32(v.Y); return dx*dx + dy*dy }
	da, db := distance(a), distance(b)
	if min(da, db) > radius*radius {
		return 0
	}
	if da < db {
		return 1
	}
	return 2
}
func (t *terminalView) handleTerminalTouch(g core.C, e pointer.Event, cw, ch int) {
	switch e.Kind {
	case pointer.Press:
		if t.touchPending || t.touchScrolling || t.touchHandle != 0 {
			return
		}
		t.touchID = e.PointerID
		t.touchOrigin = e.Position
		t.touchScrollY = e.Position.Y
		t.scrollRemainder = 0
		t.touchHandle = t.hitSelectionHandle(g, e.Position, cw, ch)
		if t.touchHandle != 0 {
			t.anchor, t.caret = min(t.anchor, t.caret), max(t.anchor, t.caret)
		} else {
			t.selected = false
			t.selecting = false
			t.touchPending = true
			t.pressedImage = t.imageAt(e.Position, cw, ch)
			t.touchDeadline = g.Now.Add(terminalLongPress)
			g.Execute(op.InvalidateCmd{At: t.touchDeadline})
		}
		g.Execute(pointer.GrabCmd{Tag: t, ID: e.PointerID})
	case pointer.Drag:
		if e.PointerID != t.touchID {
			return
		}
		t.updateTouchSelection(g, cw, ch)
		if t.touchHandle != 0 {
			// A stationary long press can still deliver move events. Only turn
			// a paste gesture into a selection after a deliberate drag.
			if t.menuAtCursor {
				delta := e.Position.Sub(t.touchOrigin)
				slop := float32(g.Dp(unit.Dp(8)))
				if delta.X*delta.X+delta.Y*delta.Y <= slop*slop {
					return
				}
			}
			p := e.Position
			// Handles sit below the selected row; keep the dragged endpoint on that row.
			p.Y -= float32(ch) / 2
			at := t.touchCell(p, cw, ch)
			t.pasteOnly, t.menuAtCursor = false, false
			t.menuAtEnd = t.touchHandle == 2
			if t.touchHandle == 1 {
				t.anchor = min(at, t.caret)
			} else {
				t.caret = max(at, t.anchor)
			}
			return
		}
		if t.touchPending {
			delta := e.Position.Sub(t.touchOrigin)
			slop := float32(g.Dp(unit.Dp(8)))
			if delta.X*delta.X+delta.Y*delta.Y <= slop*slop {
				return
			}
			t.touchPending = false
			t.touchScrolling = true
			t.pressedImage = ""
		}
		if t.touchScrolling {
			wheel := e
			wheel.Source = pointer.Mouse
			wheel.Kind = pointer.Scroll
			wheel.Scroll.Y = t.touchScrollY - e.Position.Y
			t.touchScrollY = e.Position.Y
			t.handleTerminalPointer(g, wheel, cw, ch)
		}
	case pointer.Release, pointer.Cancel:
		if e.PointerID != t.touchID {
			return
		}
		if e.Kind == pointer.Release {
			t.updateTouchSelection(g, cw, ch)
			// Defer the mouse click until release so a swipe or long press never
			// activates a control in the remote TUI.
			if t.touchPending && t.pressedImage != "" {
				if t.imageAt(e.Position, cw, ch) == t.pressedImage {
					t.session.openImagePreview(t.pressedImage)
				}
			} else if t.touchPending && t.scroll == 0 && t.frame.Mouse && t.session.sshEnded == "" {
				click := e
				click.Source = pointer.Mouse
				click.Buttons = pointer.ButtonPrimary
				click.Kind = pointer.Press
				t.reportTerminalMouse(click, cw, ch)
				click.Kind = pointer.Release
				click.Buttons = 0
				t.reportTerminalMouse(click, cw, ch)
			}
		}
		t.touchPending = false
		t.pressedImage = ""
		t.touchScrolling = false
		t.touchHandle = 0
		t.selecting = false
	}
}
func (t *terminalView) updateTouchSelection(g core.C, cw, ch int) {
	if !t.touchPending {
		return
	}
	if g.Now.Before(t.touchDeadline) {
		g.Execute(op.InvalidateCmd{At: t.touchDeadline})
		return
	}
	t.touchPending = false
	if len(t.frame.Cells) == 0 {
		return
	}
	at := t.touchCell(t.touchOrigin, cw, ch)
	for at > 0 && t.frame.Cells[at].Width == 0 {
		at--
	}
	lo, hi := at, at
	t.menuAtCursor = t.scroll == 0 && t.frame.CursorVisible && t.frame.Cursor.In(image.Rect(0, 0, t.frame.Columns, t.frame.Rows))
	t.pasteOnly = false
	word := func(i int) bool {
		s := t.frame.Cells[i].Content
		r, _ := utf8.DecodeRuneInString(s)
		return r == '_' || unicode.IsDigit(r) || unicode.IsLetter(r) && !unicode.Is(unicode.Han, r)
	}
	if word(at) {
		row := at / max(1, t.frame.Columns) * t.frame.Columns
		for lo > row && word(lo-1) {
			lo--
		}
		for hi+1 < min(row+t.frame.Columns, len(t.frame.Cells)) && word(hi+1) {
			hi++
		}
	} else if strings.TrimSpace(t.frame.Cells[at].Content) == "" {
		// A paste goes to the live PTY cursor, not the blank cell touched.
		// Keep the selection itself where the user pressed for handle drags.
		t.pasteOnly = t.menuAtCursor
	}
	t.menuAtEnd = false
	t.anchor, t.caret = lo, hi
	t.selected = true
	t.selecting = true
	t.touchHandle = 2
	// Request another frame so the compact copy toolbar reflects selection.
	g.Execute(op.InvalidateCmd{})
}
func (t *terminalView) paintSelectionHandles(g core.C, cw, ch int) {
	if !t.selected || t.pasteOnly || t.frame.Columns <= 0 {
		return
	}
	a, b := t.selectionHandlePositions(cw, ch)
	r := max(3, g.Dp(unit.Dp(5)))
	for _, p := range []image.Point{a, b} {
		p.X = min(max(r, p.X), max(r, g.Constraints.Max.X-r))
		p.Y = min(p.Y, max(r, g.Constraints.Max.Y-r))
		paint.FillShape(g.Ops, t.palette().caret, clip.Ellipse(image.Rect(p.X-r, p.Y-r, p.X+r, p.Y+r)).Op(g.Ops))
	}
}
