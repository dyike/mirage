package ui

import (
	"image"

	"github.com/dyike/keel/gio/f32"
)

type displayMode int

const (
	displayFit displayMode = iota
	displayFill
	displayPixels
)

func (s *screen) setDisplayMode(mode displayMode) {
	s.cancelTouch()
	s.viewMode, s.zoom, s.pan = mode, 1, f32.Point{}
	s.transform(s.viewSize)
}

func (s *screen) transform(size image.Point) {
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
			if size == canvas {
				s.keyboardOffset = 0
				if !s.keyboard {
					s.keyboardView = image.Point{}
				}
			}
		}
	}
	x, y := float32(canvas.X)/float32(s.uiW), float32(canvas.Y)/float32(s.uiH)
	base := min(1, x, y)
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
	excessX := max(0, (float32(s.uiW)*s.scale-float32(canvas.X))/2)
	excessY := max(0, (float32(s.uiH)*s.scale-float32(canvas.Y))/2)
	s.pan.X = max(-excessX, min(excessX, s.pan.X))
	s.pan.Y = max(-excessY, min(excessY, s.pan.Y))
	s.origin = f32.Pt((float32(canvas.X)-float32(s.uiW)*s.scale)/2+s.pan.X, (float32(canvas.Y)-float32(s.uiH)*s.scale)/2+s.pan.Y)
	if canvas.Y > size.Y {
		bottom := float32(max(1, size.Y-s.keyboardInset))
		minimum := min(0, bottom-(s.origin.Y+float32(s.uiH)*s.scale))
		if s.keyboardVisible != size || s.keyboardLastInset != s.keyboardInset {
			// The protocol reports a pointer, not the text insertion caret.
			// Reveal the bottom of the desktop predictably rather than
			// assuming the last pointer position is the active input field.
			s.keyboardOffset = minimum
		}
		s.keyboardOffset = max(minimum, min(0, s.keyboardOffset))
		s.origin.Y += s.keyboardOffset
	}
	s.keyboardVisible, s.keyboardLastInset = size, s.keyboardInset
	if s.mode == modeTrackpad && s.touch.cursorSet {
		s.pointerAt = s.localPoint(s.touch.cursor)
	}
}

func (s *screen) keyboardViewportActive() bool {
	return s.keyboardView.X == s.viewSize.X && s.keyboardView.Y > s.viewSize.Y
}

// Moving the trackpad pointer toward an obscured part of the desktop scrolls
// that part into view, without sending a remote scroll or changing the scale.
func (s *screen) revealKeyboardPoint(p f32.Point) {
	if !s.keyboardViewportActive() || s.scale <= 0 {
		return
	}
	y := s.localPoint(p).Y
	bottom := float32(max(1, s.viewSize.Y-s.keyboardInset))
	if y > bottom {
		s.keyboardOffset -= y - bottom
	} else if y < 0 {
		s.keyboardOffset -= y
	} else {
		return
	}
	s.transform(s.viewSize)
}
