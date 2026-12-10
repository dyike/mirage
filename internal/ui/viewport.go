package ui

import (
	"image"
	"math"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/unit"
)

// safeCanvasSize applies the same per-edge pixel rounding as the mobile
// screen widget's padding, so the first display request matches its layout.
func (a *App) safeCanvasSize() image.Point {
	m := unit.Metric{PxPerDp: a.pxPerDp}
	return image.Pt(
		max(0, a.viewPx.X-m.Dp(unit.Dp(a.safeLeft))-m.Dp(unit.Dp(a.safeRight))),
		max(0, a.viewPx.Y-m.Dp(unit.Dp(a.safeTop))-m.Dp(unit.Dp(a.safeBottom))),
	)
}

type displayMode int

const (
	displayFit displayMode = iota
	displayFill
	displayPixels
)

func (s *screen) setDisplayMode(mode displayMode) {
	s.cancelTouch()
	s.viewMode, s.zoom, s.pan = mode, 1, f32.Point{}
	if mode == displayFill {
		// Keep the remote menu bar visible; excess height is cropped at the bottom.
		s.pan.Y = math.MaxFloat32
	}
	if mode == displayPixels {
		height := s.viewSize.Y
		if s.keyboardView.Y > height {
			height = s.keyboardView.Y
		}
		s.pan.Y = max(0, float32(s.displayBounds().Dy()-height)/2)
		s.keyboardOffset = 0
	}
	s.transform(s.viewSize)
	s.traceViewport("click")
	s.viewportTracePending = true
}

func (s *screen) transform(size image.Point) {
	if s.onCanvas != nil {
		// Adaptation controls the base fit; magnification and panning remain
		// local and must not change the requested remote resolution.
		s.viewMode = displayFit
	}
	previousScale := s.scale
	s.viewSize = size
	s.scale = 0
	if s.uiW <= 0 || s.uiH <= 0 || size.X <= 0 || size.Y <= 0 {
		return
	}
	canvas := size
	if s.keyboardView != (image.Point{}) {
		switch {
		case size.X != s.keyboardView.X || size.Y > s.keyboardView.Y:
			// Rotation and window resizing must not keep an old viewport.
			s.keyboardView, s.keyboardOffset = image.Point{}, 0
			if s.keyboard {
				s.keyboardView = size
			}
		default:
			canvas = s.keyboardView
			if size == canvas && !s.keyboard {
				s.keyboardOffset = 0
				s.keyboardView = image.Point{}
			}
		}
	}
	keepFillTop := s.viewMode == displayFill && canvas != s.canvas && previousScale > 0 && math.Abs(float64(s.origin.Y+float32(s.displayBounds().Min.Y)*previousScale)) < 0.01
	if canvas != s.canvas {
		// The keyboard keeps its pre-keyboard canvas, so showing it does
		// not resize the remote desktop.
		s.canvas = canvas
		if s.onCanvas != nil {
			s.onCanvas(canvas)
		}
	}
	bounds := s.displayBounds()
	w, h := bounds.Dx(), bounds.Dy()
	x, y := float32(canvas.X)/float32(w), float32(canvas.Y)/float32(h)
	base := min(1, x, y)
	// A selected monitor should fit the viewport even when its transmitted
	// resolution is smaller than a Retina canvas. Actual Size retains 1:1.
	if s.upscale || !s.displayCrop.Empty() {
		base = min(x, y)
	}
	switch s.viewMode {
	case displayFill:
		base = max(x, y)
	case displayPixels:
		base = 1
	}
	if s.zoom == 0 {
		s.zoom = 1
	}
	s.scale = base * s.zoom
	excessX := max(0, (float32(w)*s.scale-float32(canvas.X))/2)
	excessY := max(0, (float32(h)*s.scale-float32(canvas.Y))/2)
	if keepFillTop {
		s.pan.Y = excessY
	}
	s.pan.X = max(-excessX, min(excessX, s.pan.X))
	s.pan.Y = max(-excessY, min(excessY, s.pan.Y))
	s.origin = f32.Pt((float32(canvas.X)-float32(w)*s.scale)/2+s.pan.X, (float32(canvas.Y)-float32(h)*s.scale)/2+s.pan.Y)
	s.origin = s.origin.Sub(f32.Pt(float32(bounds.Min.X), float32(bounds.Min.Y)).Mul(s.scale))
	if canvas.Y > size.Y || s.keyboardInset > 0 {
		bottom := float32(max(1, size.Y-s.keyboardInset))
		minimum := min(0, bottom-(s.origin.Y+float32(bounds.Max.Y)*s.scale))
		if canvas.Y > size.Y && (s.keyboardVisible != size || s.keyboardLastInset != s.keyboardInset) {
			// The protocol reports a pointer, not the text insertion caret.
			// Start at the bottom, then reveal the last input point in both
			// direct-touch and trackpad modes.
			s.keyboardOffset = minimum
			if s.touch.cursorSet {
				// Keep the last input point visible as well. Bottom alignment
				// alone can scroll a focused text field above the viewport.
				y := s.origin.Y + s.touch.cursor.Y*s.scale + s.keyboardOffset
				top := min(max(float32(24), float32(s.keyboardTopInset)), bottom/2)
				clearance := min(float32(24), bottom/4)
				if y < top {
					s.keyboardOffset += top - y
				} else if y > bottom-clearance {
					s.keyboardOffset -= y - (bottom - clearance)
				}
			}
		}
		s.keyboardOffset = max(minimum, min(s.keyboardScrollTop(s.origin.Y), s.keyboardOffset))
		s.origin.Y += s.keyboardOffset
	}
	s.keyboardVisible, s.keyboardLastInset = size, s.keyboardInset
	if s.mode == modeTrackpad && s.touchPointer {
		s.ensureTouchCursor()
		if s.touch.cursorSet {
			s.pointerIn, s.pointerAt = true, s.localPoint(s.touch.cursor)
		}
	}
}

func (s *screen) keyboardViewportActive() bool {
	if s.keyboardInset > 0 {
		return true
	}
	return s.keyboardView.X == s.viewSize.X && s.keyboardView.Y > s.viewSize.Y
}

// Reveal a trackpad pointer that reaches an obscured part of the desktop,
// without moving its input hotspot, scrolling the remote app, or rescaling.
func (s *screen) revealTouchPointer(p f32.Point) {
	if s.scale <= 0 || s.viewSize.X <= 0 || s.viewSize.Y <= 0 {
		return
	}
	at := s.localPoint(p)
	var d f32.Point
	right := float32(max(1, s.viewSize.X-1))
	bottom := float32(max(1, s.viewSize.Y-s.keyboardInset-1))
	top := float32(0)
	if s.keyboardViewportActive() {
		top = min(float32(s.keyboardTopInset), bottom/2)
	}
	if at.X > right {
		d.X = right - at.X
	} else if at.X < 0 {
		d.X = -at.X
	}
	if at.Y > bottom {
		d.Y = bottom - at.Y
	} else if at.Y < top {
		d.Y = top - at.Y
	}
	if d == (f32.Point{}) {
		return
	}
	s.pan.X += d.X
	if s.keyboardViewportActive() {
		s.keyboardOffset += d.Y
	} else {
		s.pan.Y += d.Y
	}
	s.transform(s.viewSize)
}
