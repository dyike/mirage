package ui

import (
	"image"
	"image/color"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
)

// Some WayVNC captures arrive as zero RGB pixels with an all-one opacity
// mask and a zero hotspot (observed at 48x48 and 60x60). There is no shape to
// recover from that packet. Keep this narrowly scoped to large solid black
// squares; small dots, text cursors and shaped black arrows remain valid.
func blackCursorBlock(img *image.RGBA, hot image.Point) bool {
	if img == nil || hot != (image.Point{}) {
		return false
	}
	b := img.Bounds()
	if b.Dx() < 32 || b.Dx() != b.Dy() {
		return false
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.RGBAAt(x, y) != (color.RGBA{A: 255}) {
				return false
			}
		}
	}
	return true
}

func cursorOpaqueBounds(img *image.RGBA) image.Rectangle {
	var bounds image.Rectangle
	if img == nil {
		return bounds
	}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		row := img.Pix[img.PixOffset(img.Rect.Min.X, y):]
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if row[(x-img.Rect.Min.X)*4+3] != 0 {
				bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return bounds
}

func (s *screen) usingTouchPointer() bool {
	return s.mode == modeTrackpad && s.touchPointer && s.touch.cursorSet && s.pointerIn
}

func (s *screen) touchCursorVisible() bool {
	p := s.localPoint(s.touch.cursor)
	return p.X >= 0 && p.X < float32(s.viewSize.X) && p.Y >= 0 && p.Y < float32(max(1, s.viewSize.Y-s.keyboardInset))
}

// A touch device has no OS mouse to fall back to. Start in the visible center,
// including when the keyboard is already open, without sending a remote click.
func (s *screen) ensureTouchCursor() {
	if s.touch.cursorSet || s.scale <= 0 || s.viewSize.X <= 0 || s.viewSize.Y <= 0 {
		return
	}
	p := f32.Pt(float32(s.viewSize.X)/2, float32(max(1, s.viewSize.Y-s.keyboardInset))/2)
	s.touch.cursor, s.touch.cursorSet = s.clampRemote(s.remoteF(p)), true
}

// Follow desktop scaling within a compact readable range on touch devices.
// Physical mice retain the remote scale; the input hotspot never changes.
func (s *screen) cursorScale(gtx core.C) float32 {
	scale := s.scale
	if s.usingTouchPointer() {
		size := s.cursor.Size()
		if side := max(size.X, size.Y); side > 0 {
			scale = min(max(scale, float32(gtx.Dp(12))/float32(side)), float32(gtx.Dp(18))/float32(side))
		}
	}
	return scale
}

// Default arrow for servers that send no cursor bitmap, including macOS's
// system-cursor IDs. A white fill and dark border work on both desktop themes.
func (s *screen) drawTouchPointer(gtx core.C) {
	dp := float32(gtx.Dp(16)) / 25
	sx, sy := float32(1), float32(1)
	if s.pointerAt.X+20*dp >= float32(s.viewSize.X) {
		sx = -1
	}
	if s.pointerAt.Y+27*dp >= float32(s.viewSize.Y-s.keyboardInset) {
		sy = -1
	}
	// Point inward at viewport edges instead of clipping almost the entire
	// arrow. The tip remains at the same remote-input hotspot.
	position := op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(sx, sy)).Offset(s.pointerAt)).Push(gtx.Ops)
	defer position.Pop()
	var path clip.Path
	path.Begin(gtx.Ops)
	path.MoveTo(f32.Pt(0, 0))
	for _, p := range []f32.Point{f32.Pt(0, 22), f32.Pt(6, 16), f32.Pt(10, 25), f32.Pt(14, 23), f32.Pt(10, 14), f32.Pt(18, 14)} {
		path.LineTo(p.Mul(dp))
	}
	path.Close()
	shape := path.End()
	paint.FillShape(gtx.Ops, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, clip.Outline{Path: shape}.Op())
	paint.FillShape(gtx.Ops, color.NRGBA{R: 20, G: 20, B: 24, A: 255}, clip.Stroke{Path: shape, Width: 1.5 * dp}.Op())
}
