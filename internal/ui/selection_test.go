package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"

	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// tickAt runs the selection timer as a frame at wall-clock time now.
func tickAt(s *screen, now time.Time) {
	var router input.Router
	s.selectionTick(core.C{Source: router.Source(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: now})
}

func TestPointerCancellationCannotLeaveIdleSelection(t *testing.T) {
	for _, selecting := range []bool{false, true} {
		s, h := mouseHarness(t)
		s.setMode(modeTouch)
		h.frame()
		h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(400, 400), Time: time.Second})
		h.frame()
		if len(s.touch.fingers) != 1 {
			t.Fatal("test touch did not reach the remote screen")
		}
		pressedAt := s.touch.pressedAt
		if selecting {
			tickAt(s, pressedAt.Add(selectHold))
			if !s.touch.selecting {
				t.Fatal("test hold did not start a selection")
			}
		}
		// Gio normalizes platform cancellation into an event with no
		// source or ID. Exercise that normalization through the real router.
		h.router.Queue(pointer.Event{Kind: pointer.Cancel, Source: pointer.Touch, PointerID: 1})
		h.frame()
		if len(s.touch.fingers) != 0 || s.touch.selecting || s.touch.dragging {
			t.Fatalf("cancellation left a ghost finger: %+v", s.touch)
		}
		n := len(buttonEvents(s))
		tickAt(s, pressedAt.Add(time.Minute))
		if s.bubble != nil || len(buttonEvents(s)) != n {
			t.Fatal("watching the screen after cancellation generated a selection")
		}
		if selecting && buttonEvents(s)[n-1].buttons != 0 {
			t.Fatal("cancellation left the remote selection button held")
		}
	}
}

func TestMeasurementCannotSelectBeforeQueuedTouchRelease(t *testing.T) {
	s, h := mouseHarness(t)
	s.setMode(modeTouch)
	h.frame()
	position := f32.Pt(400, 400)
	h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: position, Time: time.Second})
	h.frame()
	h.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: position, Time: time.Second + 40*time.Millisecond})
	// A layout measurement cannot read the queued release. It must not
	// convert the old pressed state into a long hold while drawing is delayed.
	s.selectionTick(core.C{Source: h.router.Source().Disabled(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: s.touch.pressedAt.Add(time.Second)})
	if s.touch.selecting || len(buttonEvents(s)) != 0 {
		t.Fatal("measurement started a long press with a release already queued")
	}
	h.frame()
	if s.bubble != nil || len(s.touch.fingers) != 0 {
		t.Fatal("a completed quick tap left selection actions while watching")
	}
}

func buttonEvents(s *screen) []inputEvent {
	var out []inputEvent
	for _, ev := range s.input.(*recordedInput).q {
		if !ev.isKey && !ev.isScroll {
			out = append(out, ev)
		}
	}
	return out
}

func TestDirectHoldSelectsAndOffersBubble(t *testing.T) {
	s := gestureTrackpad()
	s.setMode(modeTouch)
	haptics := 0
	s.haptic = func() { haptics++ }
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	tickAt(s, s.touch.pressedAt.Add(selectHold-time.Millisecond))
	if s.touch.selecting || len(buttonEvents(s)) != 0 {
		t.Fatal("selection started before the hold time")
	}
	tickAt(s, s.touch.pressedAt.Add(selectHold))
	events := buttonEvents(s)
	if !s.touch.selecting || haptics != 1 || len(events) != 2 || events[1].buttons != rfb.ButtonLeft || events[1].pos != image.Pt(400, 400) {
		t.Fatalf("hold did not press at the finger: selecting=%v haptics=%d events=%+v", s.touch.selecting, haptics, events)
	}
	// Small movements extend the selection right away, without a slop.
	sendTouch(s, pointer.Drag, 1, 103, 100, time.Second+500*time.Millisecond)
	last := buttonEvents(s)[len(buttonEvents(s))-1]
	if last.buttons != rfb.ButtonLeft || last.pos != image.Pt(412, 400) {
		t.Fatalf("selection did not follow the finger: %+v", last)
	}
	sendTouch(s, pointer.Release, 1, 103, 100, time.Second+600*time.Millisecond)
	last = buttonEvents(s)[len(buttonEvents(s))-1]
	if last.buttons != 0 || s.touch.selecting || s.bubble == nil || s.bubble.to != s.touch.cursor || !s.bubble.handles {
		t.Fatalf("lift did not end the selection with a bubble: %+v bubble=%+v", last, s.bubble)
	}
	if _, ok := s.bubblePoint(); !ok {
		t.Fatal("bubble point is not on screen")
	}
}

func TestQuickDragIsNotASelection(t *testing.T) {
	s := gestureTrackpad()
	s.setMode(modeTouch)
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Drag, 1, 140, 100, time.Second+50*time.Millisecond)
	tickAt(s, s.touch.pressedAt.Add(time.Second))
	sendTouch(s, pointer.Release, 1, 140, 100, time.Second+time.Second)
	if s.touch.selecting || s.bubble != nil {
		t.Fatal("a quick drag became a selection")
	}
}

func TestTrackpadOneFingerNeverHoldsTheButton(t *testing.T) {
	// A finger often rests before it moves a trackpad pointer, or returns
	// right after a tap: either way it only moves the pointer.
	s := gestureTrackpad()
	gestureTap(s, time.Second)
	s.input.(*recordedInput).q = nil
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second+100*time.Millisecond)
	tickAt(s, s.touch.pressedAt.Add(3*time.Second))
	sendTouch(s, pointer.Drag, 1, 140, 100, time.Second+3*time.Second)
	sendTouch(s, pointer.Release, 1, 140, 100, time.Second+3100*time.Millisecond)
	for _, ev := range buttonEvents(s) {
		if ev.buttons != 0 {
			t.Fatalf("one finger pressed a button: %+v", ev)
		}
	}
	if s.touch.selecting || s.touch.dragging || s.bubble != nil {
		t.Fatal("one finger started a selection or drag")
	}
}

func TestTrackpadDoubleClickLeavesEditingMenuClosed(t *testing.T) {
	s := gestureTrackpad()
	gestureTap(s, time.Second)
	gestureTap(s, time.Second+150*time.Millisecond)
	if s.bubble != nil {
		t.Fatalf("double click opened editing actions: %+v", s.bubble)
	}
	if clicks := buttonEvents(s); len(clicks) != 6 || clicks[1].buttons != rfb.ButtonLeft || clicks[4].buttons != rfb.ButtonLeft {
		t.Fatalf("expected two remote clicks: %v", clicks)
	}
}

func TestSelectionExpiresAndModeChangeDismisses(t *testing.T) {
	s, _, _ := selectRange(t)
	tickAt(s, time.Now().Add(bubbleLife/2))
	if s.bubble == nil {
		t.Fatal("selection actions went away too soon")
	}
	tickAt(s, time.Now().Add(bubbleLife+time.Second))
	if s.bubble != nil {
		t.Fatal("selection actions outlived bubbleLife")
	}
	s, _, _ = selectRange(t)
	s.setMode(modeTrackpad)
	if s.bubble != nil {
		t.Fatal("changing mode kept the handles")
	}
}

func TestSecondFingerCancelsHold(t *testing.T) {
	s := gestureTrackpad()
	s.setMode(modeTouch)
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Press, 2, 200, 100, time.Second+50*time.Millisecond)
	tickAt(s, s.touch.pressedAt.Add(time.Second))
	if s.touch.selecting || len(buttonEvents(s)) != 0 {
		t.Fatal("two fingers started a selection")
	}
}

func TestDirectDoubleTapClicksSamePixel(t *testing.T) {
	s := gestureTrackpad()
	s.setMode(modeTouch)
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Release, 1, 100, 100, time.Second+40*time.Millisecond)
	if s.bubble != nil {
		t.Fatal("a single tap offered the bubble")
	}
	// The second tap lands a few dp away, as fingers do.
	sendTouch(s, pointer.Press, 1, 108, 105, time.Second+150*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 108, 105, time.Second+190*time.Millisecond)
	var clicks []image.Point
	for _, ev := range buttonEvents(s) {
		if ev.buttons == rfb.ButtonLeft {
			clicks = append(clicks, ev.pos)
		}
	}
	if len(clicks) != 2 || clicks[0] != clicks[1] || s.bubble != nil {
		t.Fatalf("double tap clicked %v bubble=%v", clicks, s.bubble)
	}
}

func TestDirectTapsFarApartAreSeparateClicks(t *testing.T) {
	s := gestureTrackpad()
	s.setMode(modeTouch)
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Release, 1, 100, 100, time.Second+40*time.Millisecond)
	sendTouch(s, pointer.Press, 1, 300, 100, time.Second+150*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 300, 100, time.Second+190*time.Millisecond)
	var clicks []image.Point
	for _, ev := range buttonEvents(s) {
		if ev.buttons == rfb.ButtonLeft {
			clicks = append(clicks, ev.pos)
		}
	}
	if len(clicks) != 2 || clicks[0] == clicks[1] || s.bubble != nil {
		t.Fatalf("distant taps were merged: %v bubble=%v", clicks, s.bubble)
	}
}

func TestBubbleShortcutAndExpiry(t *testing.T) {
	s := touchScreen()
	s.offerSelection(s.touch.cursor, s.touch.cursor)
	s.shortcut(rfb.XKSuperL, rfb.RuneKeysym('c'))
	var keys []inputEvent
	for _, ev := range s.input.(*recordedInput).q {
		if ev.isKey {
			keys = append(keys, ev)
		}
	}
	c := rfb.RuneKeysym('c')
	want := []inputEvent{{isKey: true, sym: rfb.XKSuperL, down: true}, {isKey: true, sym: c, down: true}, {isKey: true, sym: c}, {isKey: true, sym: rfb.XKSuperL}}
	if len(keys) != len(want) || s.bubble != nil {
		t.Fatalf("shortcut sent %+v bubble=%v", keys, s.bubble)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("shortcut key %d = %+v, want %+v", i, keys[i], want[i])
		}
	}
	s.offerSelection(s.touch.cursor, s.touch.cursor)
	tickAt(s, time.Now().Add(bubbleLife+time.Second))
	if s.bubble != nil {
		t.Fatal("bubble outlived its time")
	}
}

func TestSelectionPansZoomedViewAtEdge(t *testing.T) {
	s := gestureTrackpad()
	s.setMode(modeTouch)
	s.zoom = 2
	s.transform(s.viewSize)
	sendTouch(s, pointer.Press, 1, 1020, 400, time.Second)
	tickAt(s, s.touch.pressedAt.Add(selectHold))
	before := s.origin
	tickAt(s, s.touch.pressedAt.Add(selectHold+16*time.Millisecond))
	if s.origin.X >= before.X {
		t.Fatalf("view did not pan toward the right edge: %v -> %v", before, s.origin)
	}
	last := buttonEvents(s)[len(buttonEvents(s))-1]
	if last.buttons != rfb.ButtonLeft || !last.move {
		t.Fatalf("pan did not drag the selection along: %+v", last)
	}
}

// selectRange makes a dragged selection from (100,100) to (130,100) in
// direct mode and returns its remote ends.
func selectRange(t *testing.T) (*screen, f32.Point, f32.Point) {
	t.Helper()
	s := gestureTrackpad()
	s.setMode(modeTouch)
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	tickAt(s, s.touch.pressedAt.Add(selectHold))
	sendTouch(s, pointer.Drag, 1, 130, 100, time.Second+500*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 130, 100, time.Second+600*time.Millisecond)
	if s.bubble == nil || !s.bubble.handles {
		t.Fatalf("no adjustable selection: %+v", s.bubble)
	}
	return s, s.bubble.from, s.bubble.to
}

func TestDraggingEndHandleReselectsFromStart(t *testing.T) {
	s, from, to := selectRange(t)
	s.input.(*recordedInput).q = nil
	// Grab the end knob, below the end point, and pull it 10 dp right.
	_, knob := s.handleKnobs(core.C{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
	sendTouch(s, pointer.Press, 1, knob.X, knob.Y, 2*time.Second)
	sendTouch(s, pointer.Drag, 1, knob.X+10, knob.Y, 2*time.Second+50*time.Millisecond)
	sendTouch(s, pointer.Release, 1, knob.X+10, knob.Y, 2*time.Second+100*time.Millisecond)
	events := buttonEvents(s)
	if len(events) < 4 || events[1].buttons != rfb.ButtonLeft || events[1].pos != imagePt(ptOf(from)) {
		t.Fatalf("handle drag did not press at the start: %+v", events)
	}
	last := events[len(events)-1]
	wantEnd := to.Add(f32.Pt(10/s.scale, 0))
	if last.buttons != 0 || s.bubble == nil || s.bubble.from != from || imagePt(ptOf(s.bubble.to)) != imagePt(ptOf(wantEnd)) {
		t.Fatalf("selection not extended: last=%+v bubble=%+v want end %v", last, s.bubble, wantEnd)
	}
}

func TestDraggingStartHandleReselectsFromEnd(t *testing.T) {
	s, from, to := selectRange(t)
	s.input.(*recordedInput).q = nil
	knob, _ := s.handleKnobs(core.C{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}})
	sendTouch(s, pointer.Press, 1, knob.X, knob.Y, 2*time.Second)
	sendTouch(s, pointer.Drag, 1, knob.X-10, knob.Y, 2*time.Second+50*time.Millisecond)
	sendTouch(s, pointer.Release, 1, knob.X-10, knob.Y, 2*time.Second+100*time.Millisecond)
	events := buttonEvents(s)
	if len(events) < 4 || events[1].pos != imagePt(ptOf(to)) {
		t.Fatalf("start handle did not anchor at the end: %+v", events)
	}
	if s.bubble == nil || s.bubble.from != to || s.bubble.to.X >= from.X {
		t.Fatalf("start not moved left of %v: %+v", from, s.bubble)
	}
}

func TestTouchElsewhereDismissesSelection(t *testing.T) {
	s, _, _ := selectRange(t)
	sendTouch(s, pointer.Press, 1, 600, 600, 2*time.Second)
	if s.bubble != nil || s.touch.handle != 0 {
		t.Fatal("a touch away from the handles kept the selection")
	}
}

func TestTypingDismissesSelection(t *testing.T) {
	s, _, _ := selectRange(t)
	s.typeText("a")
	if s.bubble != nil {
		t.Fatal("typing kept the selection actions")
	}
}

func TestCutShortcut(t *testing.T) {
	s := touchScreen()
	s.offerSelection(f32.Pt(1, 1), f32.Pt(9, 1))
	s.shortcut(rfb.XKControlL, rfb.RuneKeysym('x'))
	var keys []inputEvent
	for _, ev := range s.input.(*recordedInput).q {
		if ev.isKey {
			keys = append(keys, ev)
		}
	}
	if len(keys) != 4 || keys[0].sym != rfb.XKControlL || keys[1].sym != rfb.RuneKeysym('x') || s.bubble != nil {
		t.Fatalf("cut sent %+v", keys)
	}
}

func TestTrackpadThreeFingerDragSelects(t *testing.T) {
	s := gestureTrackpad()
	start := imagePt(ptOf(s.touch.cursor))
	at := time.Second
	sendTouch(s, pointer.Press, 1, 300, 300, at)
	sendTouch(s, pointer.Press, 2, 340, 300, at+10*time.Millisecond)
	sendTouch(s, pointer.Press, 3, 380, 300, at+20*time.Millisecond)
	if !s.touch.threeDrag || !s.touch.selecting {
		t.Fatal("three fingers did not start a drag")
	}
	events := buttonEvents(s)
	if len(events) != 2 || events[1].buttons != rfb.ButtonLeft || events[1].pos != start {
		t.Fatalf("three-finger drag did not press at the pointer: %+v", events)
	}
	// All three move 10 dp right: the pointer follows with the button held.
	for i, x := range []float32{310, 350, 390} {
		sendTouch(s, pointer.Drag, pointer.ID(i+1), x, 300, at+100*time.Millisecond)
	}
	last := buttonEvents(s)[len(buttonEvents(s))-1]
	if last.buttons != rfb.ButtonLeft || !last.move || last.pos.X <= start.X {
		t.Fatalf("pointer did not follow the fingers: %+v", last)
	}
	// Lifting one finger ends the drag; the others lifting do nothing.
	sendTouch(s, pointer.Release, 3, 390, 300, at+200*time.Millisecond)
	if s.touch.threeDrag || s.bubble == nil || s.bubble.handles {
		t.Fatalf("lift did not end the drag with actions: %+v", s.bubble)
	}
	n := len(buttonEvents(s))
	if buttonEvents(s)[n-1].buttons != 0 {
		t.Fatal("button still held after the lift")
	}
	sendTouch(s, pointer.Release, 2, 350, 300, at+220*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 310, 300, at+240*time.Millisecond)
	if len(buttonEvents(s)) != n {
		t.Fatalf("remaining fingers clicked: %+v", buttonEvents(s)[n:])
	}
}

func TestDirectModeIgnoresThreeFingers(t *testing.T) {
	s := gestureTrackpad()
	s.setMode(modeTouch)
	sendTouch(s, pointer.Press, 1, 300, 300, time.Second)
	sendTouch(s, pointer.Press, 2, 340, 300, time.Second+10*time.Millisecond)
	sendTouch(s, pointer.Press, 3, 380, 300, time.Second+20*time.Millisecond)
	if s.touch.threeDrag || len(buttonEvents(s)) != 0 {
		t.Fatal("direct mode started a three-finger drag")
	}
}

func TestTouchModeThreeFingerDragSelects(t *testing.T) {
	s := gestureTrackpad()
	s.setMode(modeTouch)
	s.onThreeFingerEdit = func(uint32) {}
	at := time.Second
	sendTouch(s, pointer.Press, 1, 300, 300, at)
	sendTouch(s, pointer.Press, 2, 340, 300, at+10*time.Millisecond)
	sendTouch(s, pointer.Press, 3, 380, 300, at+20*time.Millisecond)
	for i, x := range []float32{340, 380, 420} {
		sendTouch(s, pointer.Drag, pointer.ID(i+1), x, 300, at+100*time.Millisecond)
	}
	if !s.touch.threeDrag || !s.touch.selecting {
		t.Fatal("touch mode three-finger drag did not start selecting")
	}
	sendTouch(s, pointer.Release, 3, 420, 300, at+200*time.Millisecond)
	if s.touch.threeDrag || s.bubble == nil {
		t.Fatalf("touch mode three-finger drag did not offer selection bubble: %+v", s.bubble)
	}
}

func TestSelectionBubbleStaysWithinSafeViewport(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.safeTop, s.a.safeBottom, s.a.safeLeft, s.a.safeRight = 59, 34, 0, 0
	h.size = image.Pt(390, 844)
	s.screen.mode = modeTouch
	h.frame()

	for _, pt := range []struct {
		name     string
		from, to f32.Point
	}{
		{"top-left", f32.Pt(5, 5), f32.Pt(40, 10)},
		{"bottom-right", f32.Pt(950, 760), f32.Pt(1020, 765)},
		{"center", f32.Pt(300, 350), f32.Pt(700, 350)},
	} {
		t.Run(pt.name, func(t *testing.T) {
			s.screen.offerSelection(pt.from, pt.to)
			h.frame()
			r := h.control(t, "Selection actions", semantic.Unknown)
			safe := image.Rect(8, int(s.a.safeTop)+12, 390-8, 844-int(s.a.safeBottom)-12)
			if !r.In(safe) {
				t.Fatalf("%s bubble %v escaped safe viewport %v", pt.name, r, safe)
			}
		})
	}
}
