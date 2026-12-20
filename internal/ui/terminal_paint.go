package ui

import (
	"image"
	"image/color"
	"runtime"
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/text"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/store"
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
func (t *terminalView) paintTerminalRows(gtx core.C, fontSize int, palette terminalPalette) {
	f := &t.frame
	cw, ch := t.cellW, t.cellH
	if len(t.rowPaints) != f.Rows {
		t.rowPaints = make([]terminalRowPaint, f.Rows)
	}
	for y := 0; y < f.Rows; y++ {
		lo, hi := -1, -1
		if t.selected && !t.menuAtCursor {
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

// Draw the cursor separately so blinking never invalidates cached terminal rows.
func (t *terminalView) paintCursor(gtx core.C, prefs store.Preferences) {
	p := t.frame.Cursor
	if !p.In(image.Rect(0, 0, t.frame.Columns, t.frame.Rows)) {
		return
	}
	if t.caretEpoch.IsZero() || p != t.caretPosition {
		t.caretEpoch, t.caretPosition = gtx.Now, p
	}
	if t.focused && !prefs.TerminalCursorSteady {
		const interval = 500 * time.Millisecond
		phase := gtx.Now.Sub(t.caretEpoch) / interval
		gtx.Execute(op.InvalidateCmd{At: t.caretEpoch.Add((phase + 1) * interval)})
		if phase%2 != 0 {
			return
		}
	}

	row := t.frame.Cells[p.Y*t.frame.Columns : (p.Y+1)*t.frame.Columns]
	for p.X > 0 && row[p.X].Width == 0 {
		p.X--
	}
	cell := row[p.X]
	k := t.rowPaints[p.Y].key
	width := k.cw * max(1, cell.Width)
	box := image.Rect(0, 0, width, k.ch)
	offset := op.Offset(image.Pt(p.X*k.cw, p.Y*k.ch)).Push(gtx.Ops)
	defer offset.Pop()
	thickness := max(1, gtx.Dp(unit.Dp(2)))
	ink := cursorColor(prefs.TerminalCursorColor, prefs.TerminalTheme)
	switch cursorShape(prefs.TerminalCursorShape) {
	case "block":
		// Paint the character again against the cursor fill, preserving its
		// font, width and decorations even for a wide glyph under the cursor.
		cell.Style.Fg, cell.Style.Bg = k.palette.background, ink
		cell.Style.Attrs &^= uv.AttrReverse
		k.lo, k.hi = -1, -1
		area := clip.Rect(box).Push(gtx.Ops)
		paintTerminalRow(gtx, []uv.Cell{cell}, k)
		area.Pop()
		return
	case "bar":
		box.Max.X = min(thickness, width)
	default:
		box.Min.Y = max(0, k.ch-thickness)
	}
	paint.FillShape(gtx.Ops, ink, clip.Rect(box).Op())
}

func isSimpleASCII(s string) bool {
	return len(s) == 1 && s[0] >= 0x21 && s[0] <= 0x7e
}

func paintTerminalRow(gtx core.C, row []uv.Cell, k terminalRowKey) {
	n := len(row)
	if n == 0 {
		return
	}

	// Pass 1: coalesce contiguous background spans into single FillShape ops.
	var lastStyle uv.Style
	var lastSelected, haveColors bool
	var fg, bg color.NRGBA
	bgStart, bgEnd := -1, -1
	var spanBg color.NRGBA
	flushBg := func() {
		if bgStart >= 0 && bgEnd > bgStart {
			paint.FillShape(gtx.Ops, spanBg, clip.Rect(image.Rect(bgStart*k.cw, 0, bgEnd*k.cw, k.ch)).Op())
		}
		bgStart, bgEnd = -1, -1
	}
	for x, cell := range row {
		if cell.Width == 0 {
			continue
		}
		selected := k.lo >= 0 && x+cell.Width-1 >= k.lo && x <= k.hi
		if !haveColors || selected != lastSelected || !cell.Style.Equal(&lastStyle) {
			fg, bg = terminalCellColors(cell, k.palette, selected)
			lastStyle, lastSelected, haveColors = cell.Style, selected, true
		}
		end := x + cell.Width
		if bgStart >= 0 && bg == spanBg && x == bgEnd {
			bgEnd = end
		} else {
			flushBg()
			bgStart, bgEnd, spanBg = x, end, bg
		}
	}
	flushBg()

	// Pass 2: draw glyphs (batching contiguous ASCII runs on desktop) and coalesce underlines.
	haveColors = false
	ulStart, ulEnd := -1, -1
	var spanUl color.NRGBA
	flushUl := func() {
		if ulStart >= 0 && ulEnd > ulStart {
			paint.FillShape(gtx.Ops, spanUl, clip.Rect(image.Rect(ulStart*k.cw, k.ch-2, ulEnd*k.cw, k.ch-1)).Op())
		}
		ulStart, ulEnd = -1, -1
	}

	var runBuf strings.Builder
	runStart := -1
	runLen := 0
	var runFg color.NRGBA
	var runBold, runItalic bool
	flushRun := func() {
		if runLen == 0 {
			return
		}
		offset := op.Offset(image.Pt(runStart*k.cw, 0)).Push(gtx.Ops)
		g := gtx
		g.Constraints.Min = image.Point{}
		g.Constraints.Max = image.Pt(10000, 10000)
		label := terminalLabel(runBuf.String(), k.fontSize)
		label.Color = runFg
		label.Font.Typeface = k.typeface
		if runBold {
			label.Font.Weight = font.Bold
		}
		if runItalic {
			label.Font.Style = font.Italic
		}
		if k.baseline > 0 {
			rec := op.Record(g.Ops)
			dim := label.Layout(g)
			call := rec.Stop()
			box := clip.Rect(image.Rect(0, 0, k.cw*runLen+2, k.ch)).Push(gtx.Ops)
			yOff := op.Offset(image.Pt(0, k.baseline-(dim.Size.Y-dim.Baseline))).Push(gtx.Ops)
			call.Add(gtx.Ops)
			yOff.Pop()
			box.Pop()
		} else {
			g.Constraints.Max = image.Pt(k.cw*runLen+2, k.ch)
			label.Layout(g)
		}
		offset.Pop()
		runBuf.Reset()
		runStart, runLen = -1, 0
	}

	for x, cell := range row {
		if cell.Width == 0 {
			continue
		}
		selected := k.lo >= 0 && x+cell.Width-1 >= k.lo && x <= k.hi
		if !haveColors || selected != lastSelected || !cell.Style.Equal(&lastStyle) {
			fg, bg = terminalCellColors(cell, k.palette, selected)
			lastStyle, lastSelected, haveColors = cell.Style, selected, true
		}
		if cell.Style.Underline != uv.UnderlineNone {
			end := x + cell.Width
			if ulStart >= 0 && fg == spanUl && x == ulEnd {
				ulEnd = end
			} else {
				flushUl()
				ulStart, ulEnd, spanUl = x, end, fg
			}
		} else if ulStart >= 0 {
			flushUl()
		}

		visible := cell.Content != "" && cell.Content != " " && cell.Style.Attrs&uv.AttrConceal == 0
		if !visible {
			flushRun()
			continue
		}
		bold := cell.Style.Attrs&uv.AttrBold != 0
		italic := cell.Style.Attrs&uv.AttrItalic != 0
		if cell.Width == 1 && isSimpleASCII(cell.Content) {
			if runLen > 0 && x == runStart+runLen && fg == runFg && bold == runBold && italic == runItalic {
				runBuf.WriteByte(cell.Content[0])
				runLen++
				continue
			}
			flushRun()
			runStart = x
			runLen = 1
			runFg, runBold, runItalic = fg, bold, italic
			runBuf.WriteByte(cell.Content[0])
			continue
		}

		flushRun()
		offset := op.Offset(image.Pt(x*k.cw, 0)).Push(gtx.Ops)
		g := gtx
		g.Constraints.Min = image.Point{}
		g.Constraints.Max = image.Pt(k.cw*cell.Width+2, k.ch)
		label := terminalLabel(cell.Content, k.fontSize)
		label.Color = fg
		label.Font.Typeface = k.typeface
		if bold {
			label.Font.Weight = font.Bold
		}
		if italic {
			label.Font.Style = font.Italic
		}
		if k.baseline > 0 {
			availWidth := k.cw * cell.Width
			if cell.Width == 1 && x+1 < len(row) {
				next := row[x+1]
				if next.Width == 1 && (next.Content == "" || next.Content == " ") {
					nextSel := k.lo >= 0 && x+1 >= k.lo && x+1 <= k.hi
					if nextSel == selected {
						availWidth = k.cw * 2
					}
				}
			}
			paintTerminalGlyph(g, label, k.cw*cell.Width, availWidth, k.ch, k.baseline)
		} else {
			label.Layout(g)
		}
		offset.Pop()
	}
	flushRun()
	flushUl()
}
