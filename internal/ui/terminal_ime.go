package ui

import (
	"github.com/charmbracelet/x/ansi"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
	"image"
)

// Like keel-rex, only preedit text belongs to the local editor. A committed
// command is remote state and cannot be replaced by subsequent IME ranges.
type terminalIME struct {
	text      []rune
	selection key.Range
	composing bool
}

type terminalNativeComposition struct {
	text   []rune
	caret  int
	active bool
}

// SetNativeComposition updates inline preedit text reported by a platform
// input bridge (such as iOS's hidden UITextView) without sending it to SSH.
func (a *App) SetNativeComposition(text string, caret int, active bool) {
	if !active || text == "" {
		a.nativeComposition = terminalNativeComposition{}
		return
	}
	runes := []rune(text)
	a.nativeComposition = terminalNativeComposition{
		text:   runes,
		caret:  max(0, min(caret, len(runes))),
		active: true,
	}
	if a.sess != nil && a.sess.terminalView != nil && a.sess.sshEnded == "" {
		a.sess.terminalView.scroll = 0
		a.sess.terminalView.selected = false
	}
}

func (i *terminalIME) edit(e key.EditEvent) {
	start, end := min(e.Range.Start, e.Range.End), max(e.Range.Start, e.Range.End)
	start, end = max(0, min(start, len(i.text))), max(0, min(end, len(i.text)))
	text := append([]rune(nil), i.text[:start]...)
	text = append(text, []rune(e.Text)...)
	i.text = append(text, i.text[end:]...)
	pos := start + len([]rune(e.Text))
	i.selection = key.Range{Start: pos, End: pos}
}
func (i *terminalIME) flush(send func(string) bool) {
	if i.composing {
		return
	}
	if len(i.text) > 0 && !send(string(i.text)) {
		return
	}
	*i = terminalIME{}
}
func (t *terminalView) flushIME() {
	if t.session.sshEnded != "" {
		t.ime = terminalIME{}
		return
	}
	t.ime.flush(func(text string) bool {
		var ok bool
		if chars := []rune(text); t.dockModifiers() != 0 && len(chars) == 1 {
			ok = t.terminal.Key(terminalDockEvent(chars[0], t.dockModifiers()))
			if ok {
				t.clearTransientDockModifiers()
			}
		} else {
			ok = t.terminal.Text(text, false)
		}
		if ok {
			t.clearTransientDockModifiers()
		}
		t.send(ok)
		return ok
	})
}
func (t *terminalView) activePreedit() ([]rune, int, bool) {
	i := &t.ime
	if i.composing && len(i.text) > 0 {
		return i.text, max(0, min(i.selection.End, len(i.text))), true
	}
	if t.focused && t.session != nil && t.session.a != nil && t.session.sshEnded == "" {
		if nc := t.session.a.nativeComposition; nc.active && len(nc.text) > 0 {
			return nc.text, max(0, min(nc.caret, len(nc.text))), true
		}
	}
	return nil, 0, false
}

func (t *terminalView) layoutIME(gtx core.C, cw, ch int) {
	i := &t.ime
	start, end := max(0, min(i.selection.Start, len(i.text))), max(0, min(i.selection.End, len(i.text)))
	x := max(0, min(t.frame.Cursor.X*cw, gtx.Constraints.Max.X-cw))
	y := max(0, min(t.frame.Cursor.Y*ch, gtx.Constraints.Max.Y-ch))
	caretX := x
	var bounds image.Rectangle
	if preedit, preeditEnd, ok := t.activePreedit(); ok && t.scroll == 0 {
		needed := max(cw, ansi.StringWidth(string(preedit))*cw)
		drawX := max(0, min(x, gtx.Constraints.Max.X-needed))
		value := ansi.Truncate(string(preedit), max(1, (gtx.Constraints.Max.X-drawX)/cw), "")
		width := max(cw, ansi.StringWidth(value)*cw)
		bounds = image.Rect(drawX, y, drawX+width, y+ch)
		paint.FillShape(gtx.Ops, t.palette().background, clip.Rect(bounds).Op())
		offset := op.Offset(image.Pt(drawX, y)).Push(gtx.Ops)
		label := terminalLabel(value, t.fontSize())
		label.Color = t.palette().foreground
		local := gtx
		local.Constraints.Min = image.Point{}
		local.Constraints.Max = image.Pt(width, ch)
		if t.cellBaseline > 0 {
			paintTerminalGlyph(local, label, width, width, ch, t.cellBaseline)
		} else {
			label.Layout(local)
		}
		offset.Pop()
		paint.FillShape(gtx.Ops, t.palette().caret, clip.Rect(image.Rect(drawX, y+ch-1, drawX+width, y+ch)).Op())
		caretX = min(drawX+ansi.StringWidth(string(preedit[:preeditEnd]))*cw, gtx.Constraints.Max.X-1)
	}
	gtx.Execute(key.SnippetCmd{Tag: t, Snippet: key.Snippet{Range: key.Range{Start: 0, End: len(i.text)}, Text: string(i.text)}})
	baseline := float32(ch) * .8
	if t.cellBaseline > 0 {
		baseline = float32(t.cellBaseline)
	}
	gtx.Execute(key.SelectionCmd{Tag: t, Range: key.Range{Start: start, End: end}, Caret: key.Caret{Pos: f32.Pt(float32(caretX), float32(y)+baseline), Ascent: baseline, Descent: float32(ch) - baseline}, CompositionBounds: bounds})
}
