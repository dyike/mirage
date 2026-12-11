package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
)

func TestFilledDesktopCanPanHorizontallyWhileTyping(t *testing.T) {
	for _, mode := range []pointerMode{modeTrackpad, modeTouch} {
		s := touchScreen()
		s.uiW, s.uiH, s.viewMode, s.mode = 1920, 1080, displayFill, mode
		s.transform(image.Pt(390, 844))
		s.setKeyboard(true)
		s.keyboardFocusPadding = 70
		s.transform(image.Pt(390, 410))
		pan, scale := s.pan, s.scale
		for i, ev := range []pointer.Event{
			{Kind: pointer.Press, PointerID: 1, Position: f32.Pt(80, 150)},
			{Kind: pointer.Press, PointerID: 2, Position: f32.Pt(150, 150)},
			{Kind: pointer.Drag, PointerID: 1, Position: f32.Pt(180, 150)},
			{Kind: pointer.Drag, PointerID: 2, Position: f32.Pt(250, 150)},
			{Kind: pointer.Release, PointerID: 1, Position: f32.Pt(180, 150)},
			{Kind: pointer.Release, PointerID: 2, Position: f32.Pt(250, 150)},
		} {
			sendTouch(s, ev.Kind, ev.PointerID, ev.Position.X, ev.Position.Y, time.Second+time.Duration(i)*20*time.Millisecond)
		}
		if s.pan.X != pan.X+100 || s.scale != scale || !s.keyboard || len(s.input.(*recordedInput).q) != 0 {
			t.Fatalf("mode=%v: horizontal pan moved remote input or lost keyboard/scale: pan=%v scale=%v keyboard=%v input=%+v", mode, s.pan, s.scale, s.keyboard, s.input.(*recordedInput).q)
		}
	}
}

func TestKeyDockPreservesTwoFingerGestures(t *testing.T) {
	for _, mode := range []pointerMode{modeTouch, modeTrackpad} {
		s := touchScreen()
		s.mode = mode
		s.transform(image.Pt(1024, 768))
		s.setKeyboard(true)
		s.keyboardFocusPadding = 70
		s.transform(s.viewSize) // hardware keyboard: only the key dock is visible
		sendTouch(s, pointer.Press, 1, 200, 200, time.Second)
		sendTouch(s, pointer.Press, 2, 300, 200, time.Second+20*time.Millisecond)
		if mode == modeTouch {
			sendTouch(s, pointer.Drag, 2, 400, 200, time.Second+40*time.Millisecond)
			if s.zoom <= 1 {
				t.Fatal("key dock swallowed pinch-to-zoom")
			}
		} else {
			sendTouch(s, pointer.Drag, 1, 200, 260, time.Second+40*time.Millisecond)
			sendTouch(s, pointer.Drag, 2, 300, 260, time.Second+60*time.Millisecond)
			if wheelClicks(s) == 0 {
				t.Fatal("key dock swallowed remote scrolling")
			}
		}
	}
}

func TestKeyboardScrollbarDragIsLocalAndBounded(t *testing.T) {
	s := keyboardViewportScreen()
	gtx := core.C{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	if track, _, _ := s.keyboardScrollGeometry(gtx); !track.Empty() {
		t.Fatal("Fit mode exposed a local scrollbar")
	}
	s.setDisplayMode(displayFill)
	track, thumb, _ := s.keyboardScrollGeometry(gtx)
	if track.Empty() || !thumb.In(track) {
		t.Fatalf("missing keyboard scrollbar: track=%v thumb=%v", track, thumb)
	}
	at := f32.Pt(float32(thumb.Min.X), float32(thumb.Min.Y+thumb.Dy()/2))
	s.handleKeyboardScroll(gtx, pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: at})
	if !s.keyboardScroll.active {
		t.Fatal("single finger did not grab the local scrollbar")
	}
	for _, y := range []float32{-1000, 2000} {
		if !s.handleKeyboardScroll(gtx, pointer.Event{Kind: pointer.Drag, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(at.X, y)}) {
			t.Fatal("scrollbar lost a drag outside its hit area")
		}
		if y < 0 && s.keyboardOffset != 0 || y > 1000 && s.keyboardOffset != -368 {
			t.Fatalf("scrollbar escaped viewport bounds: offset=%v", s.keyboardOffset)
		}
	}
	s.handleKeyboardScroll(gtx, pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: at})
	if s.keyboardScroll.active || s.scale != 0.5 || len(s.input.(*recordedInput).q) != 0 {
		t.Fatalf("local scrolling changed remote input or zoom: active=%v scale=%v events=%+v", s.keyboardScroll.active, s.scale, s.input.(*recordedInput).q)
	}
	s.setKeyboard(false)
	s.keyboardFocusPadding = 0 // the dock was explicitly collapsed as well
	s.transform(image.Pt(1024, 768))
	track, _, _ = s.keyboardScrollGeometry(gtx)
	if !track.Empty() {
		t.Fatal("scrollbar remained after keyboard dismissal")
	}
}

func TestKeyboardScrollbarCancelDoesNotStealNextTouch(t *testing.T) {
	s := keyboardViewportScreen()
	gtx := core.C{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	_, thumb, _ := s.keyboardScrollGeometry(gtx)
	at := f32.Pt(float32(thumb.Min.X), float32(thumb.Min.Y))
	s.handleKeyboardScroll(gtx, pointer.Event{Kind: pointer.Press, PointerID: 1, Position: at})
	s.handleKeyboardScroll(gtx, pointer.Event{Kind: pointer.Cancel})
	if s.keyboardScroll.active || s.handleKeyboardScroll(gtx, pointer.Event{Kind: pointer.Press, PointerID: 2, Position: f32.Pt(100, 100)}) {
		t.Fatal("cancelled scrollbar swallowed a desktop touch")
	}
}

func TestActualSizeScrollbarReachesRemoteMenuBar(t *testing.T) {
	s := keyboardViewportScreen()
	s.setDisplayMode(displayPixels)
	s.pan.Y = 0
	s.transform(s.viewSize)
	gtx := core.C{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	track, _, _ := s.keyboardScrollGeometry(gtx)
	if track.Empty() {
		t.Fatal("actual-size scrollbar missing")
	}
	s.handleKeyboardScroll(gtx, pointer.Event{Kind: pointer.Press, PointerID: 1, Position: f32.Pt(float32(track.Min.X+1), float32(track.Min.Y))})
	if s.origin.Y != 0 {
		t.Fatalf("top of Mac desktop clipped at %v", s.origin.Y)
	}
}
