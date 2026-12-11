package ui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
)

func TestTrackpadDoesNotDrawInventedPointerWithoutServerBitmap(t *testing.T) {
	for _, remote := range []image.Point{image.Pt(1024, 768), image.Pt(4096, 2160)} {
		t.Run(fmt.Sprint(remote), func(t *testing.T) {
			a := testApp(t)
			s := touchScreen()
			s.uiW, s.uiH = remote.X, remote.Y
			a.sess = &sessionView{a: a, hideBar: true, screen: s, size: remote, rateAt: time.Now()}
			h := &appHarness{root: el.Root(a)}
			h.frame()
			tapToolbarControl(t, h, "Show toolbar")
			tapToolbarControl(t, h, "Trackpad mode")
			if s.hasCursor || !s.usingTouchPointer() || !s.touchCursorVisible() {
				t.Fatalf("trackpad did not initialize a visible default pointer: at=%v remote=%v", s.pointerAt, s.touch.cursor)
			}
			tapToolbarControl(t, h, "Hide toolbar")
			at := image.Pt(int(s.pointerAt.X)+3, int(s.pointerAt.Y)+8)
			pixels := snapshotHarness(t, h)
			if pixel := pixels.RGBAAt(at.X, at.Y); pixel.R != 0 || pixel.G != 0 || pixel.B != 0 {
				t.Fatalf("unexpected fallback arrow drawn at %v: %v", at, pixel)
			}
			// The arrow stays 25 dp high even when a 4K desktop is reduced.
			if pixel := pixels.RGBAAt(at.X, int(s.pointerAt.Y)+30); pixel.R != 0 || pixel.G != 0 || pixel.B != 0 {
				t.Fatalf("default arrow grew with the framebuffer: %v", pixel)
			}
			tapToolbarControl(t, h, "Show toolbar")
			tapToolbarControl(t, h, "Touch mode")
			tapToolbarControl(t, h, "Hide toolbar")
			pixels = snapshotHarness(t, h)
			if s.usingTouchPointer() || pixels.RGBAAt(at.X, at.Y).R != 0 {
				t.Fatal("direct-touch mode left the trackpad pointer on screen")
			}
			if len(s.input.(*recordedInput).q) != 0 {
				t.Fatal("changing pointer mode sent remote input")
			}
		})
	}
}

func TestTouchPointerStartsInVisibleKeyboardViewport(t *testing.T) {
	s := keyboardViewportScreen()
	s.touch.cursorSet = false
	s.setMode(modeTrackpad)
	if !s.touchCursorVisible() || s.pointerAt != f32.Pt(512, 200) {
		t.Fatalf("pointer started behind the keyboard: %v", s.pointerAt)
	}
	s.setMode(modeTouch)
	s.touch.cursor = f32.Point{} // outside the currently scrolled viewport
	s.setMode(modeTrackpad)
	if s.pointerAt != f32.Pt(512, 200) {
		t.Fatalf("mode switch restored a hidden pointer: %v", s.pointerAt)
	}
	if len(s.input.(*recordedInput).q) != 0 {
		t.Fatal("pointer initialization clicked the remote desktop")
	}
}

func TestMobileTrackpadInitializesPointerOnFirstFrame(t *testing.T) {
	s := touchScreen()
	s.touchPointer = true // the iOS default, also exercised on desktop hosts
	s.uiW, s.uiH = 0, 0
	s.transform(image.Pt(1024, 768))
	if s.touch.cursorSet {
		t.Fatal("pointer initialized before the remote screen size was known")
	}
	s.uiW, s.uiH = 4096, 2160
	s.transform(image.Pt(1024, 768))
	if !s.usingTouchPointer() || s.pointerAt != f32.Pt(512, 384) {
		t.Fatalf("first remote frame did not show a centered pointer: %v", s.pointerAt)
	}
	if len(s.input.(*recordedInput).q) != 0 {
		t.Fatal("opening a session sent a remote pointer event")
	}
}

func TestTouchPointerMovesAndClicksAtRenderedHotspot(t *testing.T) {
	s := touchScreen()
	s.transform(image.Pt(1024, 768))
	s.setMode(modeTrackpad)
	sendTouch(s, pointer.Press, 1, 200, 200, time.Second)
	sendTouch(s, pointer.Drag, 1, 240, 220, time.Second+30*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 240, 220, time.Second+40*time.Millisecond)
	if s.pointerAt != f32.Pt(576, 416) || !s.usingTouchPointer() {
		t.Fatalf("pointer did not follow the swipe: %v", s.pointerAt)
	}
	sendTouch(s, pointer.Press, 1, 100, 100, 2*time.Second)
	sendTouch(s, pointer.Release, 1, 100, 100, 2*time.Second+50*time.Millisecond)
	for _, event := range s.input.(*recordedInput).q {
		if event.pos != s.remotePoint(s.pointerAt) {
			t.Fatalf("input did not match the drawn pointer hotspot: %+v pointer=%v", event, s.pointerAt)
		}
	}
}

func TestTouchCursorSizeAndPhysicalMouseHandoff(t *testing.T) {
	s, h := mouseHarness(t)
	s.setMode(modeTrackpad)
	bitmap := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for i := 3; i < len(bitmap.Pix); i += 4 {
		bitmap.Pix[i] = 255
	}
	s.setCursor(bitmap, image.Pt(2, 3))
	s.scale = 0.25
	gtx := core.C{Metric: unit.Metric{PxPerDp: 2, PxPerSp: 2}}
	if scale := s.cursorScale(gtx); scale != 1.5 {
		t.Fatalf("custom pointer did not use 12 dp minimum: scale=%v", scale)
	}
	h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(400, 400)})
	h.frame()
	if s.touchPointer || s.pointerAt != f32.Pt(400, 400) || s.cursorScale(gtx) != s.scale {
		t.Fatalf("touch state overrode a physical mouse: at=%v touch=%v", s.pointerAt, s.touchPointer)
	}
}

func TestTransparentRemoteCursorKeepsTrackpadInput(t *testing.T) {
	s, h := mouseHarness(t)
	s.setMode(modeTrackpad)
	s.setCursor(image.NewRGBA(image.Rect(0, 0, 64, 64)), image.Point{})
	h.frame()
	if s.hasCursor || !s.usingTouchPointer() {
		t.Fatal("a transparent remote cursor changed trackpad input state")
	}
	pixels := snapshotHarness(t, h)
	if p := pixels.RGBAAt(int(s.pointerAt.X)+3, int(s.pointerAt.Y)+8); p.R != 0 || p.G != 0 || p.B != 0 {
		t.Fatalf("an inferred arrow was drawn for a transparent cursor: %v", p)
	}
}

func TestTouchCancellationDoesNotHideIdleTrackpadPointer(t *testing.T) {
	s, h := mouseHarness(t)
	s.setMode(modeTrackpad)
	s.keyBarPinned = true
	h.frame()
	before := s.pointerAt
	h.router.Queue(pointer.Event{Kind: pointer.Cancel})
	// Inspect the first rendered frame; a later video frame must not be
	// required to recover a pointer hidden by a cancelled touch.
	h.ops.Reset()
	h.root.Layout(layout.Context{Ops: &h.ops, Source: h.router.Source(), Now: time.Now(),
		Constraints: layout.Exact(image.Pt(1194, 834)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
	if !s.usingTouchPointer() || s.pointerAt != before {
		t.Fatalf("cancelled touch hid or moved the idle pointer: visible=%v before=%v after=%v", s.usingTouchPointer(), before, s.pointerAt)
	}
	pixels := snapshotHarness(t, h)
	if p := pixels.RGBAAt(int(before.X)+3, int(before.Y)+8); p.R != 0 || p.G != 0 || p.B != 0 {
		t.Fatalf("the cancellation frame painted an inferred arrow: %v", p)
	}
	if len(s.input.(*recordedInput).q) != 0 {
		t.Fatal("pointer recovery sent remote input")
	}
}

func TestMouseBoundaryEventsDoNotTakeOverTouchPointer(t *testing.T) {
	s, h := mouseHarness(t)
	s.setMode(modeTrackpad)
	h.frame()
	before := s.pointerAt
	for _, kind := range []pointer.Kind{pointer.Enter, pointer.Leave} {
		s.pointer(core.C{}, pointer.Event{Kind: kind, Source: pointer.Mouse})
		if !s.usingTouchPointer() || s.pointerAt != before {
			t.Fatalf("%v without mouse movement hid or moved the touch pointer: %v", kind, s.pointerAt)
		}
	}
}

func TestKeyboardKeepsTrackpadInputPointVisible(t *testing.T) {
	s := touchScreen()
	s.keyboardPanning, s.touchPointer = true, true
	s.uiW, s.uiH = 2048, 1536
	s.transform(image.Pt(1024, 768))
	s.touch.cursor, s.touch.cursorSet = f32.Pt(1024, 200), true
	s.setKeyboard(true)
	s.keyboardFocusPadding = 70
	s.transform(image.Pt(1024, 400))
	if !s.touchCursorVisible() || s.pointerAt.Y < 16 || s.scale != 0.5 {
		t.Fatalf("keyboard scrolled the input point out of sight: at=%v origin=%v scale=%v", s.pointerAt, s.origin, s.scale)
	}
	if p := s.remotePoint(s.pointerAt); p != image.Pt(1024, 200) {
		t.Fatalf("keyboard reveal changed the actual input point: %v", p)
	}
}

func TestTrackpadRevealsPointerOnZoomedDesktop(t *testing.T) {
	s := touchScreen()
	s.uiW, s.uiH, s.viewMode = 2048, 1536, displayPixels
	s.transform(image.Pt(1024, 768))
	s.setMode(modeTrackpad)
	s.touch.cursor = f32.Pt(2000, 768)
	s.showCursor()
	if !s.touchCursorVisible() || s.touch.cursor != f32.Pt(2000, 768) {
		t.Fatalf("pointer escaped the viewport or was moved to a different input point: at=%v cursor=%v", s.pointerAt, s.touch.cursor)
	}
}

func TestCursorPaddingDoesNotShrinkVisibleShape(t *testing.T) {
	s := touchScreen()
	s.transform(image.Pt(1024, 768))
	s.setMode(modeTrackpad)
	bitmap := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 20; y < 36; y++ {
		for x := 16; x < 24; x++ {
			bitmap.Pix[bitmap.PixOffset(x, y)+3] = 255
		}
	}
	s.setCursor(bitmap, image.Pt(18, 23))
	gtx := core.C{Metric: unit.Metric{PxPerDp: 2, PxPerSp: 2}}
	if !s.hasCursor || s.cursor.Size() != image.Pt(8, 16) || s.cursorHot != image.Pt(2, 3) || s.cursorScale(gtx) != 1.5 {
		t.Fatalf("transparent padding changed pointer size or hotspot: size=%v hotspot=%v scale=%v", s.cursor.Size(), s.cursorHot, s.cursorScale(gtx))
	}
	s.setCursor(nil, image.Point{})
	if s.hasCursor || !s.usingTouchPointer() {
		t.Fatal("missing cursor changed trackpad input state")
	}
}

func TestCursorFirstFramePreservesTransparency(t *testing.T) {
	s, h := mouseHarness(t)
	s.pointerIn = false
	h.frame()
	background := snapshotHarness(t, h)
	bitmap := image.NewRGBA(image.Rect(0, 0, 128, 128))
	// A padded L shape: the interior must stay transparent, including on
	// the first GPU upload at fractional scale.
	for y := 20; y < 60; y++ {
		for x := 16; x < 56; x++ {
			if x < 24 || y >= 52 {
				i := bitmap.PixOffset(x, y)
				copy(bitmap.Pix[i:i+4], []byte{255, 255, 255, 255})
			}
		}
	}
	s.setCursor(bitmap, image.Pt(16, 20))
	// The bitmap's storage must no longer be used by the queued texture.
	clear(bitmap.Pix)
	s.pointerIn, s.pointerAt = true, f32.Pt(400, 400)
	h.frame()
	pixels := snapshotHarness(t, h)
	scale := s.cursorScale(core.C{})
	inside := image.Pt(400+int(4*scale), 400+int(16*scale))
	if p := pixels.RGBAAt(inside.X, inside.Y); p.R < 220 || p.G < 220 || p.B < 220 {
		t.Fatalf("first frame lost cursor pixels: %v", p)
	}
	hole := image.Pt(400+int(24*scale), 400+int(16*scale))
	if got, want := pixels.RGBAAt(hole.X, hole.Y), background.RGBAAt(hole.X, hole.Y); got != want {
		t.Fatalf("transparent cursor interior = %v, want %v", got, want)
	}
}

func TestMalformedVNCBlackCursorFallsBackAndRecovers(t *testing.T) {
	s, h := mouseHarness(t)
	s.rejectBlackCursorBlock = true
	s.setMode(modeTrackpad)
	for _, size := range []int{48, 60} {
		bitmap := image.NewRGBA(image.Rect(0, 0, size, size))
		// Matches the captured packets: zero RGB, all opaque mask bits.
		for i := 3; i < len(bitmap.Pix); i += 4 {
			bitmap.Pix[i] = 255
		}
		s.setCursor(bitmap, image.Point{})
		h.frame()
		if s.hasCursor || !s.cursorFallback {
			t.Fatal("malformed black block was accepted")
		}
		pixels := snapshotHarness(t, h)
		at := s.pointerAt
		if p := pixels.RGBAAt(int(at.X)+3, int(at.Y)+8); p.R != 0 || p.G != 0 || p.B != 0 {
			t.Fatalf("unexpected fallback arrow drawn: %v", p)
		}
		// A transparent pixel makes this a real silhouette, not the captured
		// all-black placeholder. The next cursor must be accepted immediately.
		bitmap.Pix[3] = 0
		s.setCursor(bitmap, image.Point{})
		if !s.hasCursor || s.cursorFallback {
			t.Fatal("valid next cursor did not replace fallback")
		}
		bitmap.Pix[3] = 255
		s.rejectBlackCursorBlock = false
		s.setCursor(bitmap, image.Point{})
		if !s.hasCursor || s.cursorFallback {
			t.Fatal("workaround affected non-VNC protocol")
		}
		s.rejectBlackCursorBlock = true
	}
}

func TestNoInventedPointerAtBottomRightEdge(t *testing.T) {
	s, h := mouseHarness(t)
	s.setMode(modeTrackpad)
	// Fill the viewport so the actual remote edge has no letterbox padding.
	s.uiW, s.uiH, s.viewMode = 1194, 834, displayPixels
	s.touch.cursor = f32.Pt(1193, 833)
	s.cursorHidden = true
	h.frame()
	background := snapshotHarness(t, h)
	s.cursorHidden = false
	h.frame()
	pixels := snapshotHarness(t, h)
	if p := pixels.RGBAAt(1190, 825); p != background.RGBAAt(1190, 825) {
		t.Fatalf("unexpected flipped arrow at viewport edge: %v", p)
	}
}

func TestVNCExplicitHiddenCursorDoesNotDrawFallback(t *testing.T) {
	s, h := mouseHarness(t)
	s.respectCursorHidden = true
	s.setMode(modeTrackpad)
	s.cursorHidden = true
	s.pointerIn = false
	h.frame()
	background := snapshotHarness(t, h)
	s.pointerIn = true
	for _, img := range []*image.RGBA{image.NewRGBA(image.Rectangle{}), image.NewRGBA(image.Rect(0, 0, 32, 32))} {
		s.setCursor(img, image.Point{})
		h.frame()
		if !s.cursorHidden {
			t.Fatal("VNC hidden cursor was ignored")
		}
		got := snapshotHarness(t, h)
		at := image.Pt(int(s.pointerAt.X)+3, int(s.pointerAt.Y)+8)
		if got.RGBAAt(at.X, at.Y) != background.RGBAAt(at.X, at.Y) {
			t.Fatal("hidden cursor still drew fallback arrow")
		}
	}
	bitmap := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for i := 3; i < len(bitmap.Pix); i += 4 {
		bitmap.Pix[i] = 255
	}
	s.setCursor(bitmap, image.Point{})
	if s.cursorHidden || !s.hasCursor {
		t.Fatal("visible cursor did not recover")
	}
}

func TestTouchCursorSizeIsBoundedAtHighZoom(t *testing.T) {
	s := touchScreen()
	s.transform(image.Pt(1024, 768))
	s.setMode(modeTrackpad)
	bitmap := image.NewRGBA(image.Rect(0, 0, 60, 60))
	for i := 3; i < len(bitmap.Pix); i += 4 {
		bitmap.Pix[i] = 255
	}
	s.setCursor(bitmap, image.Pt(1, 1))
	s.scale = 4
	gtx := core.C{Metric: unit.Metric{PxPerDp: 3}}
	if got := s.cursorScale(gtx) * 60; got != 54 {
		t.Fatalf("cursor grew beyond 18dp: %v pixels", got)
	}
}
