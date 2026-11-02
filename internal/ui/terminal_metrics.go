package ui

import (
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/gio/widget/material"
	"github.com/dyike/keel/ui/core"
	"image"
)

// Mobile terminals mix a Latin mono face with a CJK fallback. They must share one
// baseline, not each align the top of its own font box with the cell top.
func terminalGridMetrics(gtx core.C, size int, face font.Typeface) (cw, ch, baseline int) {
	gtx.Constraints.Min = image.Point{}
	gtx.Constraints.Max = image.Pt(10000, 10000)
	recording := op.Record(gtx.Ops)
	defer recording.Stop()
	label := terminalLabel("M", size)
	label.Font.Typeface = face
	cw = max(1, label.Layout(gtx).Size.X)
	ascent, descent := 0, 0
	for _, weight := range []font.Weight{font.Normal, font.Bold} {
		for _, style := range []font.Style{font.Regular, font.Italic} {
			label.Text = "M国"
			label.Font.Weight, label.Font.Style = weight, style
			dim := label.Layout(gtx)
			ascent = max(ascent, dim.Size.Y-dim.Baseline)
			descent = max(descent, dim.Baseline)
		}
	}
	ch = max(gtx.Sp(unit.Sp(float32(size)*1.4)), ascent+descent)
	baseline = ascent + (ch-ascent-descent)/2
	return
}

func terminalGlyphOffset(dim core.D, width, baseline int) image.Point {
	return image.Pt(max(0, (width-dim.Size.X)/2), baseline-(dim.Size.Y-dim.Baseline))
}

// Shape without a narrow label constraint (which can insert an ellipsis),
// then position the complete cluster inside its one- or two-column cell.
func paintTerminalGlyph(gtx core.C, label material.LabelStyle, width, height, baseline int) {
	if paintTerminalEmoji(gtx, label.Text, label.TextSize, width, height) {
		return
	}
	gtx.Constraints.Min = image.Point{}
	gtx.Constraints.Max = image.Pt(10000, 10000)
	recording := op.Record(gtx.Ops)
	dim := label.Layout(gtx)
	call := recording.Stop()
	cell := clip.Rect(image.Rect(0, 0, width, height)).Push(gtx.Ops)
	offset := op.Offset(terminalGlyphOffset(dim, width, baseline)).Push(gtx.Ops)
	// Symbol fallback faces are proportional; fit a wide arrow into its cell.
	scale := float32(1)
	if dim.Size.X > width && width > 0 {
		scale = float32(width) / float32(dim.Size.X)
	}
	fit := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(scale, 1))).Push(gtx.Ops)
	call.Add(gtx.Ops)
	fit.Pop()
	offset.Pop()
	cell.Pop()
}
