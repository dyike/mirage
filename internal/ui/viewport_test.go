package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/f32"
)

func TestViewportModesAndPointerCoordinates(t *testing.T) {
	s := newScreen()
	s.uiW, s.uiH = 2000, 1000
	s.transform(image.Pt(1000, 750))
	if s.scale != 0.5 || s.origin != f32.Pt(0, 125) {
		t.Fatalf("fit: %v %v", s.scale, s.origin)
	}
	s.setDisplayMode(displayFill)
	if s.scale != 0.75 || s.origin != f32.Pt(-250, 0) {
		t.Fatalf("fill: %v %v", s.scale, s.origin)
	}
	s.setDisplayMode(displayPixels)
	if s.scale != 1 || s.origin != f32.Pt(-500, -125) {
		t.Fatalf("pixels: %v %v", s.scale, s.origin)
	}
	s.pan = f32.Pt(10000, -10000)
	s.transform(s.viewSize)
	if s.origin != f32.Pt(0, -250) {
		t.Fatalf("pan escaped screen edges: %v", s.origin)
	}
	if point := s.remotePoint(f32.Pt(100, 100)); point != image.Pt(100, 350) {
		t.Fatalf("pointer: %v", point)
	}
}
