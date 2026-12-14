package ui

import (
	"image"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"

	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func touchScreen() *screen {
	s := newScreen()
	// These fixtures model the platform-neutral raw-key/touch path. Windows
	// modifier reconciliation is exercised explicitly by windows_text_test.go.
	if s.windowsKeyboard {
		s.windowsKeyboard, s.textInput = false, nil
	}
	s.viewMode = displayFit // gesture fixtures use a fully visible 1024×768 desktop
	s.uiW, s.uiH, s.scale = 1024, 768, 1
	s.input = &recordedInput{}
	return s
}

func sendTouch(s *screen, kind pointer.Kind, finger pointer.ID, x, y float32, at time.Duration) {
	s.touchEvent(core.C{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}, pointer.Event{
		Kind: kind, Source: pointer.Touch, PointerID: finger, Position: f32.Pt(x, y), Time: at,
	})
}

func TestTouchCancelReleasesDrag(t *testing.T) {
	s := touchScreen()
	s.mode = modeTouch
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Drag, 1, 130, 100, time.Second+time.Millisecond*30)
	if !s.touch.dragging {
		t.Fatal("drag did not press the left button")
	}
	sendTouch(s, pointer.Cancel, 1, 130, 100, time.Second+time.Millisecond*40)
	if s.touch.dragging || len(s.touch.fingers) != 0 {
		t.Fatal("cancel left an active gesture")
	}
	last := s.input.(*recordedInput).q[len(s.input.(*recordedInput).q)-1]
	if last.buttons != 0 || last.isKey || last.isScroll {
		t.Fatal("cancel did not release the pointer")
	}
}

func TestTwoFingerGestureDoesNotResumeDrag(t *testing.T) {
	s := touchScreen()
	s.mode = modeTouch
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Drag, 1, 130, 100, time.Second+30*time.Millisecond)
	sendTouch(s, pointer.Press, 2, 170, 100, time.Second+40*time.Millisecond)
	if s.touch.dragging || s.input.(*recordedInput).q[len(s.input.(*recordedInput).q)-1].buttons != 0 {
		t.Fatal("second finger did not end the drag")
	}
	sendTouch(s, pointer.Release, 2, 170, 100, time.Second+50*time.Millisecond)
	queued := len(s.input.(*recordedInput).q)
	sendTouch(s, pointer.Drag, 1, 180, 100, time.Second+60*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 180, 100, time.Second+70*time.Millisecond)
	if len(s.input.(*recordedInput).q) != queued {
		t.Fatal("remaining finger generated a drag or click")
	}
}

func TestFocusLossReleasesLatchedModifiers(t *testing.T) {
	s := touchScreen()
	s.toggleLatch(rfb.XKSuperL)
	s.releaseAll()
	if s.latched(rfb.XKSuperL) {
		t.Fatal("modifier is still latched")
	}
	if len(s.input.(*recordedInput).q) != 2 || s.input.(*recordedInput).q[1].down || s.input.(*recordedInput).q[1].sym != rfb.XKSuperL {
		t.Fatal("modifier was not released remotely")
	}
}

func TestDisabledClipboardDoesNotSendLocalText(t *testing.T) {
	s := touchScreen()
	s.clipboard = false
	s.localClipboard(transfer.DataEvent{Open: func() io.ReadCloser { return io.NopCloser(strings.NewReader("private local text")) }})
	if len(s.input.(*recordedInput).q) != 0 {
		t.Fatal("disabled clipboard sent local data")
	}
}

func TestDirectPinchZoomDoesNotSendRemoteDrag(t *testing.T) {
	s := touchScreen()
	s.mode = modeTouch
	s.transform(image.Pt(1024, 768))
	sendTouch(s, pointer.Press, 1, 200, 200, time.Second)
	sendTouch(s, pointer.Press, 2, 400, 200, time.Second+10*time.Millisecond)
	sendTouch(s, pointer.Drag, 2, 600, 200, time.Second+20*time.Millisecond)
	if s.zoom != 2 || !s.touch.pinching {
		t.Fatalf("pinch zoom: %v", s.zoom)
	}
	for _, event := range s.input.(*recordedInput).q {
		if event.buttons != 0 {
			t.Fatal("pinch sent a remote mouse press")
		}
	}
}

func TestTwoFingerKeyboardViewportScrollIsLocal(t *testing.T) {
	for _, mode := range []pointerMode{modeTrackpad, modeTouch} {
		s := keyboardViewportScreen()
		s.mode = mode
		before := s.keyboardOffset
		// A preceding tap must not turn the first finger into a remote drag.
		s.touch.lastTapAt = time.Unix(0, int64(time.Second-time.Millisecond*50))
		s.touch.lastTapFinger = f32.Pt(200, 100)
		sendTouch(s, pointer.Press, 1, 200, 100, time.Second)
		sendTouch(s, pointer.Press, 2, 400, 100, time.Second+10*time.Millisecond)
		// iOS delivers the two fingers sequentially: a large intermediate
		// distance change during a parallel swipe is not a pinch.
		sendTouch(s, pointer.Drag, 1, 200, 200, time.Second+20*time.Millisecond)
		sendTouch(s, pointer.Drag, 2, 400, 200, time.Second+21*time.Millisecond)
		sendTouch(s, pointer.Release, 1, 200, 200, time.Second+30*time.Millisecond)
		sendTouch(s, pointer.Release, 2, 400, 200, time.Second+31*time.Millisecond)
		if s.keyboardOffset != before+100 || s.scale != 0.5 || s.zoom != 1 {
			t.Fatalf("mode %v: keyboard swipe changed zoom or failed to pan: offset=%v scale=%v zoom=%v", mode, s.keyboardOffset, s.scale, s.zoom)
		}
		if len(s.input.(*recordedInput).q) != 0 {
			t.Fatalf("mode %v: scrolling the keyboard viewport sent remote input: %+v", mode, s.input.(*recordedInput).q)
		}
	}
}

func TestTouchModeTwoFingerScrollDoesNotTriggerPinchZoom(t *testing.T) {
	s := touchScreen()
	s.mode = modeTouch
	s.transform(image.Pt(1024, 768))
	// Stale cursor from an earlier tap far away.
	s.touch.cursor = f32.Pt(50, 50)
	s.touch.cursorSet = true

	// Two fingers land and scroll downward in parallel while naturally drifting
	// apart by >12px over the course of the swipe.
	sendTouch(s, pointer.Press, 1, 400, 300, time.Second)
	sendTouch(s, pointer.Press, 2, 480, 300, time.Second+10*time.Millisecond)
	sendTouch(s, pointer.Drag, 1, 398, 330, time.Second+20*time.Millisecond)
	sendTouch(s, pointer.Drag, 2, 484, 332, time.Second+25*time.Millisecond)
	sendTouch(s, pointer.Drag, 1, 392, 390, time.Second+40*time.Millisecond)
	sendTouch(s, pointer.Drag, 2, 496, 395, time.Second+45*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 392, 390, time.Second+60*time.Millisecond)
	sendTouch(s, pointer.Release, 2, 496, 395, time.Second+65*time.Millisecond)

	if s.zoom != 1 || s.touch.pinching {
		t.Fatalf("two-finger scroll in Touch mode unexpectedly zoomed: zoom=%v pinching=%v", s.zoom, s.touch.pinching)
	}
	var scrolls int
	for _, ev := range s.input.(*recordedInput).q {
		if ev.isScroll || ev.buttons == rfb.ButtonWheelUp || ev.buttons == rfb.ButtonWheelDown {
			scrolls++
			if ev.pos.X < 200 || ev.pos.Y < 200 {
				t.Fatalf("scroll used stale cursor instead of finger centroid: %v", ev.pos)
			}
		}
	}
	if scrolls == 0 {
		t.Fatal("two-finger scroll in Touch mode sent no remote scroll events")
	}
}
