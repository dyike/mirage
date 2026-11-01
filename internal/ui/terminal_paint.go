package ui

import (
	"image"
	"image/color"
	"runtime"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/text"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/theme"
)

type terminalRowKey struct {
	baseline                int
	typeface                font.Typeface
	fontSize                int
	palette                 terminalPalette
	version                 uint64
	columns, cw, ch, lo, hi int
	metric                  unit.Metric
	shaper                  *text.Shaper
}
type terminalRowPaint struct {
	key   terminalRowKey
	valid bool
	ops   op.Ops
	call  op.CallOp
}

// Replay untouched rows, following keel-rex's row cache strategy. All font
// shaping happens on detached cells, after releasing the terminal mutex.
func (t *terminalView) paintTerminalRows(gtx core.C, cw, ch int) {
	f := &t.frame
	fontSize, palette := t.fontSize(), t.palette()
	if len(t.rowPaints) != f.Rows {
		t.rowPaints = make([]terminalRowPaint, f.Rows)
	}
	for y := 0; y < f.Rows; y++ {
		lo, hi := -1, -1
		if t.selected {
			a, b := min(t.anchor, t.caret), max(t.anchor, t.caret)
			start := y * f.Columns
			if b >= start && a < start+f.Columns {
				lo = max(0, a-start)
				hi = min(f.Columns-1, b-start)
			}
		}
		k := terminalRowKey{baseline: t.cellBaseline, typeface: terminalTypeface(runtime.GOOS), fontSize: fontSize, palette: palette, version: f.Versions[y], columns: f.Columns, cw: cw, ch: ch, lo: lo, hi: hi, metric: gtx.Metric, shaper: theme.Material.Shaper}
		cache := &t.rowPaints[y]
		if !cache.valid || cache.key != k {
			cache.ops.Reset()
			g := gtx
			g.Ops = &cache.ops
			record := op.Record(g.Ops)
			paintTerminalRow(g, f.Cells[y*f.Columns:(y+1)*f.Columns], k)
			cache.call = record.Stop()
			cache.key = k
			cache.valid = true
		}
		offset := op.Offset(image.Pt(0, y*ch)).Push(gtx.Ops)
		cache.call.Add(gtx.Ops)
		offset.Pop()
	}
}
func paintTerminalRow(gtx core.C, row []uv.Cell, k terminalRowKey) {
	var lastStyle uv.Style
	var lastSelected, haveColors bool
	var fg, bg color.NRGBA
	for x, cell := range row {
		if cell.Width == 0 {
			continue
		}
		selected := k.lo >= 0 && x+cell.Width-1 >= k.lo && x <= k.hi
		if !haveColors || selected != lastSelected || !cell.Style.Equal(&lastStyle) {
			fg, bg = terminalCellColors(cell, k.palette, selected)
			lastStyle, lastSelected, haveColors = cell.Style, selected, true
		}
		paint.FillShape(gtx.Ops, bg, clip.Rect(image.Rect(x*k.cw, 0, (x+cell.Width)*k.cw, k.ch)).Op())
		if cell.Content != "" && cell.Content != " " && cell.Style.Attrs&uv.AttrConceal == 0 {
			offset := op.Offset(image.Pt(x*k.cw, 0)).Push(gtx.Ops)
			g := gtx
			g.Constraints.Min = image.Point{}
			g.Constraints.Max = image.Pt(k.cw*cell.Width+2, k.ch)
			label := terminalLabel(cell.Content, k.fontSize)
			label.Color = fg
			label.Font.Typeface = k.typeface
			if cell.Style.Attrs&uv.AttrBold != 0 {
				label.Font.Weight = font.Bold
			}
			if cell.Style.Attrs&uv.AttrItalic != 0 {
				label.Font.Style = font.Italic
			}
			if k.baseline > 0 {
				paintTerminalGlyph(g, label, k.cw*cell.Width, k.ch, k.baseline)
			} else {
				label.Layout(g)
			}
			offset.Pop()
		}
		if cell.Style.Underline != uv.UnderlineNone {
			paint.FillShape(gtx.Ops, fg, clip.Rect(image.Rect(x*k.cw, k.ch-2, (x+cell.Width)*k.cw, k.ch-1)).Op())
		}
	}
}
