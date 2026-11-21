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
				t.ctrl, t.auxiliaryMods = false, 0
			}
		} else {
			ok = t.terminal.Text(text, false)
		}
		if ok {
			t.ctrl, t.auxiliaryMods = false, 0
		}
		t.send(ok)
		return ok
	})
}
func (t *terminalView) layoutIME(gtx core.C, cw, ch int) {
	i := &t.ime
	start, end := max(0, min(i.selection.Start, len(i.text))), max(0, min(i.selection.End, len(i.text)))
	x := max(0, min(t.frame.Cursor.X*cw, gtx.Constraints.Max.X-cw))
	y := max(0, min(t.frame.Cursor.Y*ch, gtx.Constraints.Max.Y-ch))
	caretX := x
	var bounds image.Rectangle
	if i.composing && len(i.text) > 0 {
		value := ansi.Truncate(string(i.text), max(1, (gtx.Constraints.Max.X-x)/cw), "")
		width := max(cw, ansi.StringWidth(value)*cw)
		bounds = image.Rect(x, y, x+width, y+ch)
		paint.FillShape(gtx.Ops, t.palette().background, clip.Rect(bounds).Op())
		offset := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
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
		paint.FillShape(gtx.Ops, t.palette().caret, clip.Rect(image.Rect(x, y+ch-1, x+width, y+ch)).Op())
		caretX = min(x+ansi.StringWidth(string(i.text[:end]))*cw, gtx.Constraints.Max.X-1)
	}
	gtx.Execute(key.SnippetCmd{Tag: t, Snippet: key.Snippet{Range: key.Range{Start: 0, End: len(i.text)}, Text: string(i.text)}})
	baseline := float32(ch) * .8
	if t.cellBaseline > 0 {
		baseline = float32(t.cellBaseline)
	}
	gtx.Execute(key.SelectionCmd{Tag: t, Range: key.Range{Start: start, End: end}, Caret: key.Caret{Pos: f32.Pt(float32(caretX), float32(y)+baseline), Ascent: baseline, Descent: float32(ch) - baseline}, CompositionBounds: bounds})
}
