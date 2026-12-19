package ui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
)

func toolbarHarness(t *testing.T, density int) (*sessionView, *appHarness) {
	t.Helper()
	a := testApp(t)
	scr := touchScreen()
	scr.clipboard = false
	s := &sessionView{a: a, conn: connection.Profile{Name: "Studio Mac", Proto: connection.ProtocolMac}, screen: scr, rateAt: time.Now(), keyboardCollapsed: true}
	a.sess = s
	h := &appHarness{root: el.Root(a), size: image.Pt(1194, 834).Mul(density), metric: unit.Metric{PxPerDp: float32(density), PxPerSp: float32(density)}}
	h.frame()
	return s, h
}

func TestToolbarDragFollowsFingerWithoutFeedbackOrRemoteInput(t *testing.T) {
	for _, source := range []pointer.Source{pointer.Touch, pointer.Mouse} {
		for _, density := range []int{1, 2} {
			t.Run(fmt.Sprintf("%v@%dx", source, density), func(t *testing.T) {
				s, h := toolbarHarness(t, density)

				tapToolbarControl(t, h, "Hide toolbar")
				grip := h.control(t, "Show toolbar", semantic.Button)
				before := grip
				start := f32.Pt(float32(grip.Min.X+grip.Dx()/2), float32(grip.Min.Y+grip.Dy()/2))
				send := func(kind pointer.Kind, delta image.Point) {
					pos := start.Add(f32.Pt(float32(delta.X*density), float32(delta.Y*density)))
					buttons := pointer.Buttons(0)
					if source == pointer.Mouse && kind != pointer.Release {
						buttons = pointer.ButtonPrimary
					}
					h.router.Queue(pointer.Event{Kind: kind, Source: source, PointerID: 1, Position: pos, Buttons: buttons})
				}
				send(pointer.Press, image.Point{})
				h.frame()
				for _, delta := range []image.Point{{40, 60}, {80, 90}} {
					send(pointer.Move, delta)
					h.frame()
					after := h.control(t, "Show toolbar", semantic.Button)
					if after.Min != before.Min.Add(delta.Mul(density)) {
						t.Fatalf("moving element drifted: before=%v delta=%v after=%v", before, delta, after)
					}
				}
				// Multiple queued samples use one painted origin, not the
				// position already updated by the previous callback.
				send(pointer.Move, image.Pt(90, 100))
				send(pointer.Move, image.Pt(100, 110))
				h.frame()
				send(pointer.Release, image.Pt(110, 120))
				h.frame()
				after := h.control(t, "Show toolbar", semantic.Button)
				if after.Min != before.Min.Add(image.Pt(110*density, 0)) || s.barDrag.active || s.barEdge != toolbarTop {
					t.Fatalf("release lost its final horizontal sample or failed to dock: before=%v after=%v state=%+v", before, after, s.barDrag)
				}
				if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
					t.Fatalf("moving local chrome sent remote input: %+v", q)
				}
			})
		}
	}
}

func TestToolbarHideUsesDraggableButtonAndRestoresPosition(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	before := h.control(t, "Session toolbar", semantic.Unknown)
	h.click(t, "Hide toolbar", semantic.Button)
	bubble := h.control(t, "Show toolbar", semantic.Button)
	if !s.hideBar || bubble.Dx() < 44 || bubble.Dy() < 44 {
		t.Fatalf("hidden toolbar did not become an accessible floating button: %v", bubble)
	}
	h.click(t, "Show toolbar", semantic.Button)
	if after := h.control(t, "Session toolbar", semantic.Unknown); s.hideBar || after != before {
		t.Fatalf("showing the toolbar lost its position: before=%v after=%v", before, after)
	}
	h.click(t, "Hide toolbar", semantic.Button)
	bubble = h.control(t, "Show toolbar", semantic.Button)
	start := f32.Pt(float32(bubble.Min.X+24), float32(bubble.Min.Y+24))
	for _, ev := range []pointer.Event{
		{Kind: pointer.Press, Position: start},
		{Kind: pointer.Move, Position: start.Add(f32.Pt(60, 80))},
		{Kind: pointer.Release, Position: start.Add(f32.Pt(60, 80))},
	} {
		ev.Source, ev.PointerID = pointer.Touch, 1
		h.router.Queue(ev)
		h.frame()
	}
	if after := h.control(t, "Show toolbar", semantic.Button); !s.hideBar || after.Min != bubble.Min.Add(image.Pt(60, 0)) || s.barEdge != toolbarTop {
		t.Fatalf("dragging the floating button expanded or misplaced it: before=%v after=%v", bubble, after)
	}
	h.click(t, "Show toolbar", semantic.Button)
	if s.hideBar {
		t.Fatal("floating button no longer opens the toolbar after being dragged")
	}
}

func TestToolbarStaysVisibleAcrossRotationKeyboardAndHide(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		s, h := toolbarHarness(t, 1)
		s.hideBar, s.barPlaced = hidden, true
		s.barPosition = f32.Pt(2000, 1500)
		for _, size := range []image.Point{{1194, 834}, {834, 1194}, {834, 400}, {600, 280}} {
			h.size = size
			s.screen.keyboard = size.Y <= 400
			s.keyboardCollapsed = !s.screen.keyboard
			s.showFn = s.screen.keyboard
			h.frame()
			if !hidden && hasSessionControl(h, "Show toolbar") {
				tapToolbarControl(t, h, "Show toolbar")
			}
			name, class := "Session toolbar", semantic.Unknown
			if hidden {
				name, class = "Show toolbar", semantic.Button
			}
			bounds := h.control(t, name, class)
			bottom := size.Y
			if s.screen.keyboard {
				bottom -= int(s.keyBarHeight())
			}
			if !bounds.In(image.Rect(0, 12, size.X, bottom-12)) {
				t.Fatalf("hidden=%v size=%v: toolbar became unreachable: %v bottom=%v", hidden, size, bounds, bottom)
			}
			if !hidden {
				for _, label := range []string{"Display settings", "Show connection information", "Zoom", "Refresh screen"} {
					class := semantic.Button
					if control := revealControl(t, h, "Session controls", label, class); !control.In(bounds) {
						t.Fatalf("%s outside toolbar: control=%v bar=%v", label, control, bounds)
					}
				}
			}
		}
	}
}

func TestToolbarDragCancellationDocksLastPosition(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	tapToolbarControl(t, h, "Hide toolbar")
	grip := h.control(t, "Show toolbar", semantic.Button)
	at := f32.Pt(float32(grip.Min.X+20), float32(grip.Min.Y+20))
	h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: at})
	h.frame()
	h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: at.Add(f32.Pt(50, 100))})
	h.frame()
	before := h.control(t, "Show toolbar", semantic.Button)
	h.router.Queue(pointer.Event{Kind: pointer.Cancel, Source: pointer.Touch})
	h.frame()
	if after := h.control(t, "Show toolbar", semantic.Button); s.barDrag.active || after.Min.X != before.Min.X || after.Min.Y != int(s.floatingChromeInset()) || s.barEdge != toolbarTop {
		t.Fatalf("cancel moved the toolbar or left a drag active: before=%v after=%v", before, after)
	}
}

func TestToolbarMoveHideAndShowPreserveKeyboardInput(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.screen.textEvents, s.screen.keyboardPanning = true, true
	h.click(t, "Keyboard", semantic.Button)
	h.size.Y = 430
	h.frame()
	tapToolbarControl(t, h, "Hide toolbar")
	grip := h.control(t, "Show toolbar", semantic.Button)
	at := f32.Pt(float32(grip.Min.X+22), float32(grip.Min.Y+22))
	s.screen.input.(*recordedInput).q = nil
	for _, ev := range []pointer.Event{
		{Kind: pointer.Press, Position: at},
		{Kind: pointer.Move, Position: at.Add(f32.Pt(60, 80))},
		{Kind: pointer.Release, Position: at.Add(f32.Pt(60, 80))},
	} {
		ev.Source, ev.PointerID = pointer.Touch, 1
		h.router.Queue(ev)
		h.frame()
	}
	h.click(t, "Show toolbar", semantic.Button)
	h.click(t, "Hide toolbar", semantic.Button)
	if !s.screen.keyboard || !h.router.Source().Focused(s.screen) {
		t.Fatalf("toolbar stole keyboard focus: keyboard=%v focused=%v", s.screen.keyboard, h.router.Source().Focused(s.screen))
	}
	if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
		t.Fatalf("toolbar interaction sent remote pointer events: %+v", q)
	}
	h.router.Queue(key.EditEvent{Text: "abc123"})
	h.frame()
	if q := s.screen.input.(*recordedInput).q; len(q) != 12 {
		t.Fatalf("toolbar interaction lost text input: %+v", q)
	}
}

func TestPinnedHUDDrag(t *testing.T) {
	for _, source := range []pointer.Source{pointer.Touch, pointer.Mouse} {
		t.Run(source.String(), func(t *testing.T) {
			s, h := toolbarHarness(t, 2)
			s.hideBar, s.infoPinned = true, true
			h.frame()
			h.frame()
			bounds := func() image.Rectangle { return h.control(t, "Pinned connection info", semantic.Unknown) }
			before := bounds()
			start := before.Min.Add(image.Pt(44, 48))
			send := func(kind pointer.Kind, delta image.Point) {
				p := start.Add(delta)
				var buttons pointer.Buttons
				if kind != pointer.Release {
					buttons = pointer.ButtonPrimary
				}
				h.router.Queue(pointer.Event{Kind: kind, Source: source, PointerID: 1, Position: f32.Pt(float32(p.X), float32(p.Y)), Buttons: buttons})
				h.frame()
			}
			send(pointer.Press, image.Point{})
			send(pointer.Move, image.Pt(120, 140))
			send(pointer.Move, image.Pt(300, 380))
			send(pointer.Release, image.Pt(300, 380))
			if got := bounds(); got.Min != before.Min.Add(image.Pt(300, 380)) {
				t.Fatalf("drag drifted: %v -> %v", before, got)
			}
			if q := s.screen.input.(*recordedInput).q; len(q) > 0 {
				t.Fatalf("remote input: %+v", q)
			}
			h.size = image.Pt(600, 480)
			h.frame()
			h.frame()
			if got := bounds(); !got.In(image.Rectangle{Max: h.size}) {
				t.Fatalf("HUD escaped after resize: %v", got)
			}
			h.click(t, "Unpin connection info", semantic.Button)
			if s.infoPinned {
				t.Fatal("close button did not unpin HUD")
			}
		})
	}
}
