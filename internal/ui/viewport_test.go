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
	if s.scale != 1 || s.origin != f32.Pt(-500, 0) {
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

func TestFillViewportAcrossRotationAndRemoteResize(t *testing.T) {
	for _, remote := range []image.Point{{1920, 1080}, {1024, 768}, {640, 480}} {
		for _, viewport := range []image.Point{{1080, 2200}, {2264, 944}, {1194, 834}, {834, 1194}} {
			s := newScreen()
			s.setDisplayMode(displayFill)
			s.uiW, s.uiH = remote.X, remote.Y
			s.transform(viewport)
			assertFilled := func() {
				t.Helper()
				const tolerance = 0.001
				if s.origin.X > tolerance || s.origin.Y > tolerance || s.origin.X+float32(s.uiW)*s.scale < float32(s.viewSize.X)-tolerance || s.origin.Y+float32(s.uiH)*s.scale < float32(s.viewSize.Y)-tolerance {
					t.Fatalf("uncovered viewport: remote=%v view=%v origin=%v scale=%v", image.Pt(s.uiW, s.uiH), s.viewSize, s.origin, s.scale)
				}
				// Every visible point must map to the remote image, not to a
				// letterbox that would be clamped to an unrelated input point.
				for _, at := range []f32.Point{f32.Pt(1, 1), f32.Pt(float32(s.viewSize.X-1), float32(s.viewSize.Y-1))} {
					p := s.remoteF(at)
					if p.X < 0 || p.Y < 0 || p.X >= float32(s.uiW) || p.Y >= float32(s.uiH) {
						t.Fatalf("visible point maps outside desktop: %v -> %v", at, p)
					}
				}
			}
			assertFilled()
			s.pan = f32.Pt(1e6, -1e6)
			s.transform(viewport)
			assertFilled()
			s.transform(image.Pt(viewport.Y, viewport.X))
			assertFilled()
			s.uiW, s.uiH = remote.Y, remote.X
			s.transform(s.viewSize)
			assertFilled()
			s.setDisplayMode(displayFit)
			if s.origin.X < -0.001 || s.origin.Y < -0.001 || float32(s.uiW)*s.scale > float32(s.viewSize.X)+0.001 || float32(s.uiH)*s.scale > float32(s.viewSize.Y)+0.001 {
				t.Fatal("Fit no longer shows the entire desktop")
			}
		}
	}
}

func TestFitEnlargesOnlyWhenUpscaling(t *testing.T) {
	s := newScreen()
	s.viewMode = displayFit
	s.uiW, s.uiH = 1280, 720
	s.transform(image.Pt(2560, 1600))
	if s.scale != 1 {
		t.Fatalf("Mac/VNC fit enlarged a small desktop: %v", s.scale)
	}
	s.upscale = true
	s.transform(s.viewSize)
	if s.scale != 2 || s.origin != f32.Pt(0, 80) {
		t.Fatalf("desktop/RDP fit: %v %v", s.scale, s.origin)
	}
	s.setDisplayMode(displayPixels)
	if s.scale != 1 || s.origin != f32.Pt(640, 440) {
		t.Fatalf("actual size enlarged the desktop: %v %v", s.scale, s.origin)
	}
	s.setDisplayMode(displayFit)
	if s.scale != 2 || s.origin != f32.Pt(0, 80) {
		t.Fatalf("returning to fit: %v %v", s.scale, s.origin)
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
	s.keyboardAnchor, s.keyboardAnchorSet = s.touch.cursor, true
	s.setKeyboard(true)
	s.keyboardFocusPadding = 70
	s.transform(image.Pt(1024, 400))
	return s
}

func TestKeyboardPanKeepsScaleAndInputCoordinates(t *testing.T) {
	s := keyboardViewportScreen()
	if s.scale != 0.5 || s.origin != f32.Pt(0, -294) {
		t.Fatalf("keyboard resized the picture instead of scrolling: scale=%v origin=%v", s.scale, s.origin)
	}
	if p := s.remotePoint(f32.Pt(500, 306)); p != image.Pt(1000, 1200) {
		t.Fatalf("shifted input points at %v", p)
	}
	if s.pointerAt != f32.Pt(500, 306) {
		t.Fatalf("cursor did not move with the picture: %v", s.pointerAt)
	}
	// Switching the input language can change the keyboard's candidate row.
	s.transform(image.Pt(1024, 450))
	if s.scale != 0.5 || s.origin.Y != -294 {
		t.Fatalf("candidate row resized the picture: scale=%v origin=%v", s.scale, s.origin)
	}
	// Expanding the special-key bar also reveals the input above the bar.
	s.dockReserve += 64
	s.transform(s.viewSize.Sub(image.Pt(0, 64)))
	if s.scale != 0.5 || s.origin.Y != -308 {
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

func TestKeyboardAndAccessoryKeepTallDesktopStationary(t *testing.T) {
	s := touchScreen()
	s.uiW, s.uiH = 1200, 2600
	s.touchPointer = true
	var requests []image.Point
	s.onCanvas = func(p image.Point) { requests = append(requests, p) }
	full := image.Pt(834, 1194)
	s.transform(full)
	scale, origin := s.scale, s.origin
	check := func(height, dock int) {
		t.Helper()
		s.dockReserve = dock
		s.transform(image.Pt(full.X, height-dock))
		if s.scale != scale || s.origin != origin || len(requests) != 1 || requests[0] != full {
			t.Fatalf("height=%d dock=%d: scale=%v origin=%v canvas requests=%v", height, dock, s.scale, s.origin, requests)
		}
	}
	s.setKeyboard(true)
	check(1194, 52)
	check(570, 52) // default trackpad pointer is now below the visible area
	check(570, 156)
	s.setKeyboard(false)
	check(810, 156)
	check(1194, 156)
	check(1194, 52)
	check(1194, 0)
}

func TestSystemKeyboardKeepsNativeWindowCanvas(t *testing.T) {
	s := touchScreen()
	s.uiW, s.uiH = 1200, 2600
	// A system-initiated keyboard can be present at first paint and stay
	// open across rotation. There is no prior unobscured layout to freeze.
	for _, full := range []image.Point{{834, 1194}, {1194, 834}} {
		s.unobscuredCanvas = full
		s.transform(image.Pt(full.X, full.Y-370))
		scale, origin := s.scale, s.origin
		if s.canvas != full || !s.keyboardViewportActive() {
			t.Fatalf("window=%v visible=%v canvas=%v", full, s.viewSize, s.canvas)
		}
		s.transform(full)
		if s.scale != scale || s.origin != origin || s.keyboardViewportActive() {
			t.Fatalf("native dismissal changed scale or position: scale=%v origin=%v", s.scale, s.origin)
		}
	}
}

func TestKeyboardViewportBoundsAndRealResize(t *testing.T) {
	s := keyboardViewportScreen()
	s.keyboardOffset = -10000
	s.transform(s.viewSize)
	if edge := s.localPoint(f32.Pt(0, float32(s.uiH))).Y; edge != float32(s.viewSize.Y) {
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
	// At the desktop edge, the preferred pointer padding yields to the
	// canvas boundary. The pointer remains reachable above the keys.
	if !s.touchCursorVisible() || s.pointerAt.Y != 382 || s.scale != 0.5 {
		t.Fatalf("trackpad pointer is obscured: %v scale=%v", s.pointerAt, s.scale)
	}
	if len(s.input.(*recordedInput).q) != 0 {
		t.Fatal("local viewport scrolling sent remote input")
	}
}

func TestKeyDockWithoutSoftwareKeyboardOnlyPansOnRequest(t *testing.T) {
	s := touchScreen()
	s.keyboardPanning = true
	full := image.Pt(1024, 768)
	s.transform(full)
	s.setKeyboard(true)
	s.dockReserve = 70
	s.transform(full.Sub(image.Pt(0, 70)))
	if s.scale != 1 || s.origin != (f32.Point{}) || !s.keyboardViewportActive() {
		t.Fatalf("hardware keyboard moved the picture: %v %v", s.scale, s.origin)
	}
	s.keyboardOffset = -1000
	s.transform(s.viewSize)
	if s.scale != 1 || s.origin.Y != -70 {
		t.Fatalf("key dock prevented revealing the desktop bottom: %v %v", s.scale, s.origin)
	}
	s.setKeyboard(false)
	s.dockReserve = 0
	s.transform(full)
	if s.origin != (f32.Point{}) || s.keyboardViewportActive() {
		t.Fatal("closing the key dock did not restore the viewport")
	}
}

func TestPinnedKeyDockCanRevealDesktopWithoutSystemKeyboard(t *testing.T) {
	s := touchScreen()
	s.keyBarPinned, s.dockReserve = true, 70
	s.transform(image.Pt(1024, 698))
	if s.keyboard || !s.keyboardViewportActive() || s.scale != 1 || s.origin != (f32.Point{}) {
		t.Fatal("pinned keys opened the keyboard or moved the desktop without a pan request")
	}
	s.keyboardOffset = -1000
	s.transform(s.viewSize)
	if s.scale != 1 || s.origin.Y != -70 {
		t.Fatalf("pinned keys prevent revealing the desktop bottom: scale=%v origin=%v", s.scale, s.origin)
	}
	s.keyBarPinned, s.dockReserve = false, 0
	s.transform(image.Pt(1024, 768))
	if s.keyboardViewportActive() || s.origin != (f32.Point{}) {
		t.Fatal("unpinning did not restore the desktop viewport")
	}
}

func TestFillKeepsRemoteMenuBarVisible(t *testing.T) {
	s := newScreen()
	s.uiW, s.uiH = 3840, 2160
	s.transform(image.Pt(1600, 800))
	s.setDisplayMode(displayFill)
	if s.origin.Y != 0 || s.remotePoint(f32.Pt(800, 0)).Y != 0 {
		t.Fatalf("Fill cropped menu bar: origin=%v", s.origin)
	}
	s.transform(image.Pt(1800, 800))
	if s.origin.Y != 0 {
		t.Fatalf("resizing cropped menu bar: %v", s.origin)
	}
	// Users can still pan down to reach the bottom of the remote desktop.
	s.pan.Y = -10000
	s.transform(s.viewSize)
	if s.origin.Y >= 0 {
		t.Fatal("Fill no longer permits vertical panning")
	}
	s.setDisplayMode(displayFill)
	if s.origin.Y != 0 {
		t.Fatal("reselecting Fill must restore the menu bar")
	}
}

func TestKeyboardRevealsDirectTouchInput(t *testing.T) {
	s := touchScreen()
	s.keyboardPanning = true
	s.mode = modeTouch
	s.uiW, s.uiH = 1024, 768
	s.transform(image.Pt(1024, 768))
	s.touch.cursor, s.touch.cursorSet = f32.Pt(500, 200), true
	s.setKeyboard(true)
	s.keyboardFocusPadding = 70
	s.transform(image.Pt(1024, 400))
	at := s.localPoint(s.touch.cursor)
	if at.Y < 24 || at.Y > 306 || s.scale != 1 {
		t.Fatalf("input hidden after keyboard opened: position=%v scale=%v", at, s.scale)
	}
	s.setKeyboard(false)
	s.keyboardFocusPadding = 0
	s.transform(image.Pt(1024, 768))
	if s.origin != (f32.Point{}) {
		t.Fatalf("keyboard close did not restore viewport: %v", s.origin)
	}
}
