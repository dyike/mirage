package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/mirage/internal/rfb"
)

func gestureTrackpad() *screen {
	s := touchScreen()
	s.uiW, s.uiH = 4096, 3072
	s.transform(image.Pt(1024, 768))
	s.setMode(modeTrackpad)
	return s
}

func gestureTap(s *screen, at time.Duration) {
	sendTouch(s, pointer.Press, 1, 100, 100, at)
	sendTouch(s, pointer.Release, 1, 100, 100, at+40*time.Millisecond)
}

func TestTrackpadDoubleTapDriftIsTwoClicksAtSameTarget(t *testing.T) {
	s := gestureTrackpad()
	want := imagePt(ptOf(s.touch.cursor))
	for _, at := range []time.Duration{time.Second, time.Second + 150*time.Millisecond} {
		sendTouch(s, pointer.Press, 1, 100, 100, at)
		sendTouch(s, pointer.Drag, 1, 106, 104, at+20*time.Millisecond)
		sendTouch(s, pointer.Release, 1, 106, 104, at+70*time.Millisecond)
	}
	clicks := 0
	for _, ev := range s.input.(*recordedInput).q {
		if ev.buttons == rfb.ButtonLeft {
			if ev.move || ev.pos != want {
				t.Fatalf("double tap became a drag or changed target: %+v want=%v", ev, want)
			}
			clicks++
		}
	}
	if clicks != 2 || s.touch.cursor != s.touch.tapCursor || s.touch.dragging {
		t.Fatalf("double tap did not finish two clicks: clicks=%d state=%+v", clicks, s.touch)
	}
}

func TestTrackpadDoubleTapThroughRouter(t *testing.T) {
	s, h := mouseHarness(t)
	s.setMode(modeTrackpad)
	h.frame()
	want := imagePt(ptOf(s.touch.cursor))
	for _, at := range []time.Duration{time.Second, time.Second + 150*time.Millisecond} {
		for _, ev := range []pointer.Event{
			{Kind: pointer.Press, Position: f32.Pt(400, 400), Time: at},
			{Kind: pointer.Move, Position: f32.Pt(406, 404), Time: at + 20*time.Millisecond},
			{Kind: pointer.Release, Position: f32.Pt(406, 404), Time: at + 70*time.Millisecond},
		} {
			ev.Source, ev.PointerID = pointer.Touch, 1
			h.router.Queue(ev)
			h.frame()
		}
	}
	clicks := 0
	for _, ev := range s.input.(*recordedInput).q {
		if ev.buttons == rfb.ButtonLeft {
			if ev.move || ev.pos != want {
				t.Fatalf("routed double tap dragged or changed its target: %+v", ev)
			}
			clicks++
		}
	}
	if clicks != 2 || !h.router.Source().Focused(s) {
		t.Fatalf("routing/focus changed double tap: clicks=%d focus=%v", clicks, h.router.Source().Focused(s))
	}
}

func TestTrackpadDeliberateSlowTapStillClicks(t *testing.T) {
	s := gestureTrackpad()
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Release, 1, 100, 100, time.Second+400*time.Millisecond)
	events := s.input.(*recordedInput).q
	if len(events) != 3 || events[1].buttons != rfb.ButtonLeft || events[2].buttons != 0 {
		t.Fatalf("a deliberate slow click was lost: %+v", events)
	}
}

func TestTrackpadSwipeAfterTapDoesNotAccidentallyDrag(t *testing.T) {
	s := gestureTrackpad()
	gestureTap(s, time.Second)
	s.input.(*recordedInput).q = nil
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second+100*time.Millisecond)
	sendTouch(s, pointer.Drag, 1, 120, 100, time.Second+120*time.Millisecond)
	sendTouch(s, pointer.Drag, 1, 140, 100, time.Second+350*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 140, 100, time.Second+400*time.Millisecond)
	for _, ev := range s.input.(*recordedInput).q {
		if !ev.move || ev.buttons != 0 {
			t.Fatalf("moving again after a click accidentally dragged: %+v", ev)
		}
	}
}

func TestTrackpadTapThenHoldDragReleasesOnEveryExit(t *testing.T) {
	for _, exit := range []string{"release", "cancel", "second finger", "mode", "keyboard", "focus"} {
		t.Run(exit, func(t *testing.T) {
			s := gestureTrackpad()
			gestureTap(s, time.Second)
			sendTouch(s, pointer.Press, 1, 100, 100, time.Second+100*time.Millisecond)
			sendTouch(s, pointer.Drag, 1, 103, 100, time.Second+300*time.Millisecond)
			if !s.touch.dragging {
				t.Fatal("tap, hold, then move did not start a drag")
			}
			s.input.(*recordedInput).q = nil
			switch exit {
			case "release":
				sendTouch(s, pointer.Release, 1, 105, 100, time.Second+400*time.Millisecond)
			case "cancel":
				sendTouch(s, pointer.Cancel, 1, 103, 100, time.Second+400*time.Millisecond)
			case "second finger":
				sendTouch(s, pointer.Press, 2, 150, 100, time.Second+400*time.Millisecond)
			case "mode":
				s.setMode(modeTouch)
			case "keyboard":
				s.setKeyboard(true)
			case "focus":
				s.releaseAll()
			}
			events := s.input.(*recordedInput).q
			if len(events) == 0 || events[len(events)-1].buttons != 0 || s.touch.dragging || s.touch.dragArmed {
				t.Fatalf("%s left the remote button down: events=%+v state=%+v", exit, events, s.touch)
			}
		})
	}
}

func TestTrackpadLiftCannotStartDrag(t *testing.T) {
	s := gestureTrackpad()
	gestureTap(s, time.Second)
	s.input.(*recordedInput).q = nil
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second+100*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 120, 100, time.Second+400*time.Millisecond)
	for _, ev := range s.input.(*recordedInput).q {
		if ev.buttons != 0 || !ev.move {
			t.Fatalf("a final lift sample started a drag: %+v", ev)
		}
	}
}

func TestTrackpadFarOrLateContactCannotArmDrag(t *testing.T) {
	for _, tc := range []struct {
		name string
		x    float32
		at   time.Duration
	}{
		{"far", 200, time.Second + 100*time.Millisecond},
		{"late", 100, time.Second + 500*time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := gestureTrackpad()
			gestureTap(s, time.Second)
			s.input.(*recordedInput).q = nil
			sendTouch(s, pointer.Press, 1, tc.x, 100, tc.at)
			sendTouch(s, pointer.Drag, 1, tc.x+20, 100, tc.at+200*time.Millisecond)
			sendTouch(s, pointer.Release, 1, tc.x+20, 100, tc.at+250*time.Millisecond)
			for _, ev := range s.input.(*recordedInput).q {
				if ev.buttons != 0 {
					t.Fatalf("unrelated contact armed a drag: %+v", ev)
				}
			}
		})
	}
}

func TestTrackpadBackAndForthSwipeDoesNotBecomeTap(t *testing.T) {
	s := gestureTrackpad()
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Drag, 1, 108, 100, time.Second+20*time.Millisecond)
	sendTouch(s, pointer.Drag, 1, 100, 100, time.Second+40*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 100, 100, time.Second+70*time.Millisecond)
	for _, ev := range s.input.(*recordedInput).q {
		if ev.buttons != 0 || !ev.move {
			t.Fatalf("returning to the starting point generated a click: %+v", ev)
		}
	}
}

func TestTrackpadNoisyStationaryTapStillClicks(t *testing.T) {
	s := gestureTrackpad()
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	for sample := 0; sample < 30; sample++ {
		sendTouch(s, pointer.Drag, 1, 100+float32(sample%2), 100, time.Second+time.Duration(sample+1)*4*time.Millisecond)
	}
	sendTouch(s, pointer.Release, 1, 100, 100, time.Second+150*time.Millisecond)
	clicks := 0
	for _, ev := range s.input.(*recordedInput).q {
		if ev.buttons == rfb.ButtonLeft {
			clicks++
		}
	}
	if clicks != 1 {
		t.Fatalf("sensor jitter swallowed the click: clicks=%d state=%+v", clicks, s.touch)
	}
}

func TestTwoFingerTapJitterDoesNotAlsoScroll(t *testing.T) {
	for _, mode := range []pointerMode{modeTrackpad, modeTouch} {
		s := gestureTrackpad()
		s.setMode(mode)
		sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
		sendTouch(s, pointer.Press, 2, 150, 100, time.Second+10*time.Millisecond)
		sendTouch(s, pointer.Drag, 1, 100, 106, time.Second+20*time.Millisecond)
		sendTouch(s, pointer.Drag, 2, 150, 106, time.Second+21*time.Millisecond)
		sendTouch(s, pointer.Release, 1, 100, 106, time.Second+60*time.Millisecond)
		sendTouch(s, pointer.Release, 2, 150, 106, time.Second+61*time.Millisecond)
		events := s.input.(*recordedInput).q
		if len(events) != 3 || events[1].buttons != rfb.ButtonRight || s.scroll != (f32.Point{}) {
			t.Fatalf("mode %d: two-finger tap scrolled or misclicked: %+v scroll=%v", mode, events, s.scroll)
		}
	}
}

func TestTwoFingerSwipeNeverClicksOnLift(t *testing.T) {
	for _, mode := range []pointerMode{modeTrackpad, modeTouch} {
		s := gestureTrackpad()
		s.setMode(mode)
		sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
		sendTouch(s, pointer.Press, 2, 150, 100, time.Second+10*time.Millisecond)
		sendTouch(s, pointer.Drag, 1, 100, 160, time.Second+20*time.Millisecond)
		sendTouch(s, pointer.Drag, 2, 150, 160, time.Second+21*time.Millisecond)
		sendTouch(s, pointer.Release, 1, 100, 160, time.Second+60*time.Millisecond)
		sendTouch(s, pointer.Release, 2, 150, 160, time.Second+61*time.Millisecond)
		for _, ev := range s.input.(*recordedInput).q {
			if ev.buttons&(rfb.ButtonLeft|rfb.ButtonRight) != 0 {
				t.Fatalf("mode %d: swipe generated a click: %+v", mode, ev)
			}
		}
	}
}

func TestTwoFingerTapStaggeredLiftsAndKeyboardJitter(t *testing.T) {
	for _, keyboard := range []bool{false, true} {
		for _, first := range []pointer.ID{1, 2} {
			s := gestureTrackpad()
			if keyboard {
				s = keyboardViewportScreen()
			}
			want := imagePt(ptOf(s.touch.cursor))
			beforeOffset := s.keyboardOffset
			sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
			sendTouch(s, pointer.Press, 2, 150, 100, time.Second+60*time.Millisecond)
			sendTouch(s, pointer.Drag, 1, 101, 100, time.Second+80*time.Millisecond)
			sendTouch(s, pointer.Drag, 2, 151, 100, time.Second+100*time.Millisecond)
			last := pointer.ID(3) - first
			x := func(id pointer.ID) float32 { return 51 + float32(id)*50 }
			sendTouch(s, pointer.Release, first, x(first), 100, time.Second+280*time.Millisecond)
			sendTouch(s, pointer.Release, last, x(last), 100, time.Second+350*time.Millisecond)
			events := s.input.(*recordedInput).q
			if len(events) != 3 || events[1].buttons != rfb.ButtonRight || events[1].pos != want || s.keyboardOffset != beforeOffset || len(s.touch.fingers) != 0 {
				t.Fatalf("keyboard=%v first=%v: right-click lost: events=%+v fingers=%v offset=%v", keyboard, first, events, s.touch.fingers, s.keyboardOffset)
			}
		}
	}
}

func TestTwoFingerTapThroughRouterWithStaggeredLifts(t *testing.T) {
	s, h := mouseHarness(t)
	s.setMode(modeTrackpad)
	h.frame()
	for _, ev := range []pointer.Event{
		{Kind: pointer.Press, PointerID: 1, Position: f32.Pt(400, 400), Time: time.Second},
		{Kind: pointer.Press, PointerID: 2, Position: f32.Pt(450, 400), Time: time.Second + 50*time.Millisecond},
		{Kind: pointer.Move, PointerID: 2, Position: f32.Pt(451, 400), Time: time.Second + 100*time.Millisecond},
		{Kind: pointer.Release, PointerID: 1, Position: f32.Pt(400, 400), Time: time.Second + 280*time.Millisecond},
		{Kind: pointer.Release, PointerID: 2, Position: f32.Pt(451, 400), Time: time.Second + 350*time.Millisecond},
	} {
		ev.Source = pointer.Touch
		h.router.Queue(ev)
		h.frame()
	}
	events := s.input.(*recordedInput).q
	if len(events) != 3 || events[1].buttons != rfb.ButtonRight || !h.router.Source().Focused(s) || len(s.touch.fingers) != 0 {
		t.Fatalf("router lost the two-finger click: %+v state=%+v", events, s.touch)
	}
}

func TestDirectTapDriftKeepsOriginalTargetAndLongPressRightClicks(t *testing.T) {
	for _, held := range []time.Duration{70 * time.Millisecond, 600 * time.Millisecond} {
		s := gestureTrackpad()
		s.setMode(modeTouch)
		sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
		sendTouch(s, pointer.Release, 1, 106, 104, time.Second+held)
		events := s.input.(*recordedInput).q
		want := rfb.ButtonLeft
		if held >= longPress {
			want = rfb.ButtonRight
		}
		if len(events) != 3 || events[1].buttons != want || events[1].pos != image.Pt(400, 400) {
			t.Fatalf("direct tap changed target or button: held=%s events=%+v", held, events)
		}
	}
}
