package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

func mouseHarness(t *testing.T) (*screen, *appHarness) {
	t.Helper()
	a := testApp(t)
	screen := touchScreen()
	screen.clipboard = false
	a.sess = &sessionView{a: a, conn: connection.Profile{Name: "Terminal", Proto: connection.ProtocolVNC}, screen: screen, size: image.Pt(1024, 768), rateAt: time.Now()}
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	return screen, harness
}

func TestMouseClickKeepsRemoteKeyboardFocus(t *testing.T) {
	screen, harness := mouseHarness(t)
	position := f32.Pt(400, 400)
	harness.router.Queue(
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: position},
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: position, Buttons: pointer.ButtonPrimary},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: position},
	)
	harness.frame()
	if !harness.router.Source().Focused(screen) {
		t.Fatal("clicking the remote screen did not retain keyboard focus")
	}
	screen.input.(*recordedInput).q = nil
	harness.router.Queue(
		key.Event{Name: key.NameCtrl, State: key.Press, Modifiers: key.ModCtrl},
		key.Event{Name: "B", State: key.Press, Modifiers: key.ModCtrl},
		key.Event{Name: "B", State: key.Release, Modifiers: key.ModCtrl},
		key.Event{Name: key.NameCtrl, State: key.Release},
		key.Event{Name: key.NameRightArrow, State: key.Press},
		key.Event{Name: key.NameRightArrow, State: key.Release},
	)
	harness.frame()
	events := screen.input.(*recordedInput).q
	if len(events) != 6 || events[0].sym != rfb.XKControlL || events[1].sym != 'b' || events[4].sym != rfb.XKRight {
		t.Fatalf("tmux prefix and resize keys were not forwarded: %+v", events)
	}
}

func TestMobileMouseClickActivatesNativeTextWithoutKeyDock(t *testing.T) {
	s, h := mouseHarness(t)
	s.textEvents = true // iPad's committed-text path, even with a physical keyboard
	for click := range 2 {
		for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
			buttons := pointer.Buttons(0)
			if kind == pointer.Press {
				buttons = pointer.ButtonPrimary
			}
			h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: buttons})
			h.frame()
			if kind == pointer.Press && h.router.TextInputState() != input.TextInputOpen {
				t.Fatalf("click %d focused only the router, not UIKit's text responder", click)
			}
		}
		if !h.router.Source().Focused(s) || s.keyboard {
			t.Fatal("physical mouse failed to focus text independently of the on-screen key dock")
		}
		s.input.(*recordedInput).q = nil
		h.router.Queue(key.EditEvent{Text: "a中"})
		h.frame()
		q := s.input.(*recordedInput).q
		if len(q) != 4 || q[0].sym != 'a' || !q[0].down || q[1].down || q[2].sym != rfb.RuneKeysym('中') || !q[2].down || q[3].down {
			t.Fatalf("native Latin/Chinese text did not reach the remote once: %+v", q)
		}
	}
}

func TestDesktopMouseClickDoesNotActivateSoftwareText(t *testing.T) {
	s, h := mouseHarness(t)
	s.textEvents = false
	h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: pointer.ButtonPrimary})
	h.frame()
	if h.router.TextInputState() == input.TextInputOpen {
		t.Fatal("desktop raw keyboard path opened the software text responder")
	}
}

func TestMouseCancelReleasesRemoteButton(t *testing.T) {
	screen, harness := mouseHarness(t)
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: pointer.ButtonPrimary})
	harness.frame()
	harness.router.Queue(pointer.Event{Kind: pointer.Cancel, Source: pointer.Mouse})
	harness.frame()
	events := screen.input.(*recordedInput).q
	if len(events) == 0 || events[len(events)-1].buttons != 0 || screen.buttons != 0 {
		t.Fatalf("canceled drag left the remote button down: %+v", events)
	}
}

func TestMouseDragPreservesButtonAcrossFrames(t *testing.T) {
	screen, harness := mouseHarness(t)
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: pointer.ButtonPrimary})
	harness.frame()
	screen.input.(*recordedInput).q = nil
	harness.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(450, 400), Buttons: pointer.ButtonPrimary})
	harness.frame()
	events := screen.input.(*recordedInput).q
	if len(events) != 1 || events[0].buttons != rfb.ButtonLeft || !events[0].move {
		t.Fatalf("drag did not hold the remote button: %+v", events)
	}
	harness.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(450, 400)})
	harness.frame()
	events = screen.input.(*recordedInput).q
	if len(events) != 2 || events[1].buttons != 0 {
		t.Fatalf("drag did not release the remote button: %+v", events)
	}
}

func TestMousePressPreservesHeldModifier(t *testing.T) {
	screen, harness := mouseHarness(t)
	position := f32.Pt(400, 400)
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: position, Buttons: pointer.ButtonPrimary}, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: position})
	harness.frame()
	harness.router.Queue(key.Event{Name: key.NameCtrl, State: key.Press, Modifiers: key.ModCtrl})
	harness.frame()
	screen.input.(*recordedInput).q = nil
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: position, Buttons: pointer.ButtonPrimary, Modifiers: key.ModCtrl})
	harness.frame()
	for _, event := range screen.input.(*recordedInput).q {
		if event.isKey && event.sym == rfb.XKControlL && !event.down {
			t.Fatal("clicking the remote screen released a held modifier")
		}
	}
}

func TestMouseFocusLossReleasesButtonsAndKeys(t *testing.T) {
	screen, harness := mouseHarness(t)
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: pointer.ButtonPrimary})
	harness.frame()
	harness.router.Queue(key.Event{Name: key.NameCtrl, State: key.Press, Modifiers: key.ModCtrl})
	harness.frame()
	screen.input.(*recordedInput).q = nil
	harness.router.Queue(key.FocusEvent{Focus: false})
	harness.frame()
	events := screen.input.(*recordedInput).q
	if len(events) != 2 || events[0].buttons != 0 || !events[1].isKey || events[1].sym != rfb.XKControlL || events[1].down || screen.buttons != 0 {
		t.Fatalf("real focus loss did not release the remote input state: %+v", events)
	}
}

func TestMouseDragAcrossToolbarRetainsCapture(t *testing.T) {
	screen, harness := mouseHarness(t)
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: pointer.ButtonPrimary})
	harness.frame()
	screen.input.(*recordedInput).q = nil
	harness.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(680, 35), Buttons: pointer.ButtonPrimary})
	harness.frame()
	harness.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(1250, 35), Buttons: pointer.ButtonPrimary})
	harness.frame()
	harness.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(1250, 35)})
	harness.frame()
	events := screen.input.(*recordedInput).q
	if len(events) != 3 || events[0].buttons != rfb.ButtonLeft || events[1].buttons != rfb.ButtonLeft || events[2].buttons != 0 {
		t.Fatalf("drag lost capture over toolbar or beyond window: %+v", events)
	}
	if !harness.router.Source().Focused(screen) {
		t.Fatal("drag transferred keyboard focus to the toolbar")
	}
}
