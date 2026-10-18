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

	"github.com/dyike/mirage/internal/rfb"
)

func touchScreen() *screen {
	s := newScreen()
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
