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

func TestFitEnlargesOnlyWhenUpscaling(t *testing.T) {
	s := newScreen()
	s.uiW, s.uiH = 1280, 720
	s.transform(image.Pt(2560, 1600))
	if s.scale != 1 {
		t.Fatalf("Mac/VNC fit enlarged a small desktop: %v", s.scale)
	}
	s.upscale = true
	s.transform(s.viewSize)
	if s.scale != 2 || s.origin != f32.Pt(0, 80) {
		t.Fatalf("RDP fit: %v %v", s.scale, s.origin)
	}
}

func TestCanvasChangesNotifyOnce(t *testing.T) {
	s := newScreen()
	var got []image.Point
	s.onCanvas = func(p image.Point) { got = append(got, p) }
	s.transform(image.Pt(1024, 768)) // no remote size yet
	s.uiW, s.uiH = 1280, 720
	s.transform(image.Pt(1024, 768))
	s.transform(image.Pt(1024, 768))
	s.transform(image.Pt(768, 1024))
	if len(got) != 2 || got[0] != image.Pt(1024, 768) || got[1] != image.Pt(768, 1024) {
		t.Fatal(got)
	}
}

func keyboardViewportScreen() *screen {
	s := touchScreen()
	s.keyboardPanning = true
	s.touchPointer = true
	s.uiW, s.uiH = 2048, 1536
	s.transform(image.Pt(1024, 768))
	s.touch.cursor, s.touch.cursorSet = f32.Pt(1000, 1200), true
	s.setKeyboard(true)
	s.keyboardInset = 70
	s.transform(image.Pt(1024, 400))
	return s
}

func TestKeyboardPanKeepsScaleAndInputCoordinates(t *testing.T) {
	s := keyboardViewportScreen()
	if s.scale != 0.5 || s.origin != f32.Pt(0, -438) {
		t.Fatalf("keyboard resized the picture instead of scrolling: scale=%v origin=%v", s.scale, s.origin)
	}
	if p := s.remotePoint(f32.Pt(500, 162)); p != image.Pt(1000, 1200) {
		t.Fatalf("shifted input points at %v", p)
	}
	if s.pointerAt != f32.Pt(500, 162) {
		t.Fatalf("cursor did not move with the picture: %v", s.pointerAt)
	}
	// Switching the input language can change the keyboard's candidate row.
	s.transform(image.Pt(1024, 450))
	if s.scale != 0.5 || s.origin.Y != -388 {
		t.Fatalf("candidate row resized the picture: scale=%v origin=%v", s.scale, s.origin)
	}
	// Expanding the special-key bar also reveals the input above the bar.
	s.keyboardInset += 64
	s.transform(s.viewSize)
	if s.scale != 0.5 || s.origin.Y != -452 {
		t.Fatalf("function bar hid the input: scale=%v origin=%v", s.scale, s.origin)
	}
}

func TestKeyboardPanPreservesDisplayModesAndRestoresView(t *testing.T) {
	for _, mode := range []displayMode{displayFit, displayFill, displayPixels} {
		s := touchScreen()
		s.keyboardPanning = true
		s.uiW, s.uiH, s.viewMode, s.zoom = 2000, 1000, mode, 1.5
		s.pan = f32.Pt(30, -20)
		full := image.Pt(1000, 750)
		s.transform(full)
		scale, origin, pan := s.scale, s.origin, s.pan
		s.setKeyboard(true)
		s.transform(image.Pt(1000, 350))
		if s.scale != scale || s.pan != pan {
			t.Fatalf("mode %v changed scale or user pan: %v %v", mode, s.scale, s.pan)
		}
		s.setKeyboard(false)
		// The final keyboard-hide notification has not arrived yet.
		s.transform(image.Pt(1000, 500))
		if s.scale != scale {
			t.Fatalf("mode %v shrank the picture during dismissal: %v", mode, s.scale)
		}
		s.transform(full)
		if s.scale != scale || s.origin != origin || s.pan != pan || s.keyboardView != (image.Point{}) {
			t.Fatalf("mode %v did not restore the original view: scale=%v origin=%v pan=%v", mode, s.scale, s.origin, s.pan)
		}
	}
}

func TestKeyboardViewportBoundsAndRealResize(t *testing.T) {
	s := keyboardViewportScreen()
	s.keyboardOffset = -10000
	s.transform(s.viewSize)
	if s.origin.Y != -438 { // picture bottom meets the unobscured viewport bottom
		t.Fatalf("scrolled beyond the desktop: %v", s.origin)
	}
	s.keyboardOffset = 10000
	s.transform(s.viewSize)
	if s.origin.Y != 0 {
		t.Fatalf("scrolled beyond the original top: %v", s.origin)
	}
	s.transform(image.Pt(600, 800))
	if s.keyboardView != s.viewSize || s.scale != float32(600)/2048 {
		t.Fatalf("real resize kept the old orientation: canvas=%v scale=%v", s.keyboardView, s.scale)
	}
}

func TestKeyboardTrackpadRevealsPointerWithoutRemoteScroll(t *testing.T) {
	s := keyboardViewportScreen()
	s.keyboardOffset = 0
	s.transform(s.viewSize)
	s.touch.cursor.Y = 1500
	s.showCursor()
	if s.pointerAt.Y != 329 || s.scale != 0.5 {
		t.Fatalf("trackpad pointer is obscured: %v scale=%v", s.pointerAt, s.scale)
	}
	if len(s.input.(*recordedInput).q) != 0 {
		t.Fatal("local viewport scrolling sent remote input")
	}
}

func TestHardwareKeyboardDoesNotShiftViewport(t *testing.T) {
	s := touchScreen()
	s.keyboardPanning = true
	full := image.Pt(1024, 768)
	s.transform(full)
	s.setKeyboard(true)
	s.keyboardInset = 70
	s.transform(full)
	if s.scale != 1 || s.origin != (f32.Point{}) || s.keyboardViewportActive() {
		t.Fatalf("hardware keyboard moved the picture: %v %v", s.scale, s.origin)
	}
}
