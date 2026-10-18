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
	x, y := float32(size.X)/float32(s.uiW), float32(size.Y)/float32(s.uiH)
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
	excessX := max(0, (float32(s.uiW)*s.scale-float32(size.X))/2)
	excessY := max(0, (float32(s.uiH)*s.scale-float32(size.Y))/2)
	s.pan.X = max(-excessX, min(excessX, s.pan.X))
	s.pan.Y = max(-excessY, min(excessY, s.pan.Y))
	s.origin = f32.Pt((float32(size.X)-float32(s.uiW)*s.scale)/2+s.pan.X, (float32(size.Y)-float32(s.uiH)*s.scale)/2+s.pan.Y)
}
