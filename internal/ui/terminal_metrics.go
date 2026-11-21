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
// then position the complete cluster inside its cell. Wide symbol / Nerd Font
// icons may extend into a trailing blank cell (availWidth > cellWidth) like
// modern GPU terminals, and scale uniformly if they still exceed availWidth.
func paintTerminalGlyph(gtx core.C, label material.LabelStyle, cellWidth, availWidth, height, baseline int) {
	if paintTerminalEmoji(gtx, label.Text, label.TextSize, cellWidth, height) {
		return
	}
	if availWidth < cellWidth {
		availWidth = cellWidth
	}
	gtx.Constraints.Min = image.Point{}
	gtx.Constraints.Max = image.Pt(10000, 10000)
	recording := op.Record(gtx.Ops)
	dim := label.Layout(gtx)
	call := recording.Stop()
	// Nerd Font icons in monospace fonts often report a 1-cell advance
	// (dim.Size.X == cellWidth) while their glyph ink extends into the trailing
	// blank cell. Always allow the clip box to span availWidth so the right
	// side of the icon is never clipped.
	boxWidth := availWidth
	cell := clip.Rect(image.Rect(0, 0, boxWidth, height)).Push(gtx.Ops)
	scale := float32(1)
	if dim.Size.X > boxWidth && boxWidth > 0 {
		scale = float32(boxWidth) / float32(dim.Size.X)
	}
	scaledW := int(float32(dim.Size.X) * scale)
	scaledH := int(float32(dim.Size.Y) * scale)
	scaledAscent := int(float32(dim.Size.Y-dim.Baseline) * scale)
	xOff := max(0, (cellWidth-scaledW)/2)
	if dim.Size.X > cellWidth && availWidth > cellWidth {
		xOff = 0 // anchor overflowing Nerd Font icons to the cell's left edge
	}
	yOff := baseline - scaledAscent
	if yOff < 0 {
		yOff = 0
	} else if yOff+scaledH > height {
		yOff = max(0, height-scaledH)
	}
	offset := op.Offset(image.Pt(xOff, yOff)).Push(gtx.Ops)
	fit := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(scale, scale))).Push(gtx.Ops)
	call.Add(gtx.Ops)
	fit.Pop()
	offset.Pop()
	cell.Pop()
}
