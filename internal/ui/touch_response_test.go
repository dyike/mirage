package ui

import (
	"fmt"
	"image"
	"math"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/mirage/internal/rfb"
)

func TestTrackpadSmallSamplesMoveImmediatelyWithoutLosingDistance(t *testing.T) {
	for _, density := range []int{1, 2} {
		t.Run(fmt.Sprintf("%dx", density), func(t *testing.T) {
			s := touchScreen()
			s.uiW, s.uiH = 4096*density, 3072*density
			s.transform(image.Pt(1024*density, 768*density))
			s.setMode(modeTrackpad)
			before := s.pointerAt
			px := float32(density)
			gtx := core.C{Metric: unit.Metric{PxPerDp: px, PxPerSp: px}}
			start := f32.Pt(100*px, 100*px)
			s.touchEvent(gtx, pointer.Event{Kind: pointer.Press, PointerID: 1, Position: start, Time: time.Second})
			var at f32.Point
			for sample := 1; sample <= 12; sample++ {
				delta := f32.Pt(float32(sample)*px, float32(sample)*px/2)
				at = start.Add(delta)
				s.touchEvent(gtx, pointer.Event{Kind: pointer.Drag, PointerID: 1, Position: at, Time: time.Second + time.Duration(sample)*8*time.Millisecond})
				want := before.Add(delta.Mul(trackpadGain))
				if math.Abs(float64(s.pointerAt.X-want.X)) > 0.01 || math.Abs(float64(s.pointerAt.Y-want.Y)) > 0.01 {
					t.Fatalf("sample %d was delayed or dropped: at=%v want=%v", sample, s.pointerAt, want)
				}
			}
			s.touchEvent(gtx, pointer.Event{Kind: pointer.Release, PointerID: 1, Position: at, Time: time.Second + 110*time.Millisecond})
			for _, event := range s.input.(*recordedInput).q {
				if !event.move || event.buttons != 0 {
					t.Fatalf("small precise swipe generated a click: %+v", event)
				}
			}
		})
	}
}

func TestTrackpadAppliesFinalLiftSample(t *testing.T) {
	s := touchScreen()
	s.transform(image.Pt(1024, 768))
	s.setMode(modeTrackpad)
	before := s.pointerAt
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Release, 1, 115, 100, time.Second+40*time.Millisecond)
	if s.pointerAt != before.Add(f32.Pt(24, 0)) {
		t.Fatalf("final sample was dropped: at=%v before=%v", s.pointerAt, before)
	}
	events := s.input.(*recordedInput).q
	if len(events) != 1 || !events[0].move || events[0].buttons != 0 {
		t.Fatalf("a short swipe turned into a click: %+v", events)
	}
}

func TestTrackpadTapAllowsTinyFingerJitter(t *testing.T) {
	s := touchScreen()
	s.transform(image.Pt(1024, 768))
	s.setMode(modeTrackpad)
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Drag, 1, 101, 100, time.Second+20*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 101, 100, time.Second+50*time.Millisecond)
	clicks := 0
	for _, event := range s.input.(*recordedInput).q {
		if event.buttons == rfb.ButtonLeft && !event.move {
			clicks++
		}
	}
	if clicks != 1 || s.touch.dragging {
		t.Fatalf("tap jitter prevented the click: %+v", s.input.(*recordedInput).q)
	}
}

func TestTrackpadTapWithFingerDriftStillClicks(t *testing.T) {
	s := touchScreen()
	s.transform(image.Pt(1024, 768))
	s.setMode(modeTrackpad)
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Drag, 1, 106, 104, time.Second+20*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 106, 104, time.Second+70*time.Millisecond)
	clicks := 0
	for _, event := range s.input.(*recordedInput).q {
		if event.buttons == rfb.ButtonLeft && !event.move {
			clicks++
		}
	}
	if clicks != 1 {
		t.Fatalf("normal finger drift swallowed the focus click: %+v", s.input.(*recordedInput).q)
	}
}

func TestTrackpadHeldDragMovesFromFirstSample(t *testing.T) {
	s := touchScreen()
	s.transform(image.Pt(1024, 768))
	s.setMode(modeTrackpad)
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second)
	sendTouch(s, pointer.Release, 1, 100, 100, time.Second+20*time.Millisecond)
	s.input.(*recordedInput).q = nil
	sendTouch(s, pointer.Press, 1, 100, 100, time.Second+100*time.Millisecond)
	if len(s.input.(*recordedInput).q) != 0 {
		t.Fatal("second contact pressed the remote button before a drag was confirmed")
	}
	sendTouch(s, pointer.Drag, 1, 101, 100, time.Second+300*time.Millisecond)
	sendTouch(s, pointer.Release, 1, 102, 100, time.Second+330*time.Millisecond)
	events := s.input.(*recordedInput).q
	if len(events) != 5 || events[1].buttons != rfb.ButtonLeft || !events[2].move || events[2].buttons != rfb.ButtonLeft || !events[3].move || events[3].buttons != rfb.ButtonLeft || events[4].buttons != 0 {
		t.Fatalf("held drag delayed movement or released the button early: %+v", events)
	}
}

func TestTrackpadPointerUpdatesWithoutRemoteFrame(t *testing.T) {
	s, h := mouseHarness(t)
	s.setMode(modeTrackpad)
	h.frame()
	before := s.pointerAt
	h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(400, 400), Time: time.Second})
	h.frame()
	h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(401, 400), Time: time.Second + 8*time.Millisecond})
	if _, scheduled := h.router.WakeupTime(); !scheduled {
		t.Fatal("touch movement did not schedule a local redraw")
	}
	h.frame()
	if s.pointerAt.X <= before.X || s.frames != 0 {
		t.Fatalf("pointer waited for a remote picture: before=%v after=%v frames=%v", before, s.pointerAt, s.frames)
	}
	pixels := snapshotHarness(t, h)
	if p := pixels.RGBAAt(int(s.pointerAt.X)+3, int(s.pointerAt.Y)+8); p.R < 220 || p.G < 220 || p.B < 220 {
		t.Fatalf("local redraw did not paint the updated pointer: %v", p)
	}
}

func TestTrackpadDriftTapKeepsKeyboardInputAndPointer(t *testing.T) {
	s, h := mouseHarness(t)
	s.textEvents, s.keyboardPanning = true, true
	s.setMode(modeTrackpad)
	h.frame()
	for _, ev := range []pointer.Event{
		{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(400, 400), Time: time.Second},
		{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(406, 404), Time: time.Second + 20*time.Millisecond},
		{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(406, 404), Time: time.Second + 70*time.Millisecond},
	} {
		h.router.Queue(ev)
		h.frame()
	}
	clicks := 0
	for _, event := range s.input.(*recordedInput).q {
		if !event.isKey && event.buttons == rfb.ButtonLeft && !event.move {
			clicks++
		}
	}
	if clicks != 1 || !h.router.Source().Focused(s) {
		t.Fatalf("finger drift lost the remote focus click: clicks=%v focus=%v", clicks, h.router.Source().Focused(s))
	}
	h.click(t, "Keyboard", semantic.Button)
	h.size = image.Pt(1194, 430)
	h.frame()
	s.input.(*recordedInput).q = nil
	h.router.Queue(key.EditEvent{Text: "abc123"})
	h.frame()
	presses := 0
	for _, event := range s.input.(*recordedInput).q {
		if event.isKey && event.down {
			presses++
		}
	}
	if presses != 6 || !h.router.Source().Focused(s) || !s.touchCursorVisible() {
		t.Fatalf("keyboard transition lost input or its visible pointer: presses=%v focus=%v pointer=%v", presses, h.router.Source().Focused(s), s.pointerAt)
	}
	// Servers may hide the cursor while typing. A touch viewer still needs
	// a visible locator, even if no custom bitmap remains.
	s.setCursor(image.NewRGBA(image.Rect(0, 0, 64, 64)), image.Point{})
	h.frame()
	pixels := snapshotHarness(t, h)
	if p := pixels.RGBAAt(int(s.pointerAt.X)+3, int(s.pointerAt.Y)+8); p.R < 220 {
		t.Fatalf("typing suppressed the default touch arrow: %v", p)
	}
}
