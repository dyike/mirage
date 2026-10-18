package ui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

func retentionHarness(t *testing.T, density int) (*sessionView, *appHarness) {
	t.Helper()
	s, h := toolbarHarness(t, density)
	s.screen.textEvents, s.screen.keyboardPanning = true, true
	h.root = s.a.WindowContent()
	h.frame()
	tapToolbarControl(t, h, "Keyboard")
	h.size.Y = 430 * density
	h.frame()
	h.router.TextInputState()
	h.afterFrame = func() {
		state := h.router.TextInputState()
		if s.a.softwareKeyboardActive && state == input.TextInputClose {
			t.Fatal("a single frame requested keyboard close before focus recovered")
		}
	}
	return s, h
}

func assertRemoteKeyboardOpen(t *testing.T, s *sessionView, h *appHarness) {
	t.Helper()
	if !s.screen.keyboard || !h.router.Source().Focused(s.screen) {
		t.Fatalf("remote keyboard lost its intent or focus: keyboard=%v focus=%v", s.screen.keyboard, h.router.Source().Focused(s.screen))
	}
	if state := h.router.TextInputState(); state == input.TextInputClose {
		t.Fatal("interaction requested that UIKit close the keyboard")
	}
}

func TestRemoteKeyboardStaysOpenOnTouchMouseAndBlankSpace(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, source := range []pointer.Source{pointer.Touch, pointer.Mouse} {
			t.Run(fmt.Sprintf("%v@%dx", source, density), func(t *testing.T) {
				s, h := retentionHarness(t, density)
				for _, at := range []f32.Point{f32.Pt(700, 180), f32.Pt(900, 230), f32.Pt(350, 80)} {
					for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
						buttons := pointer.Buttons(0)
						if source == pointer.Mouse && kind == pointer.Press {
							buttons = pointer.ButtonPrimary
						}
						h.router.Queue(pointer.Event{Kind: kind, Source: source, PointerID: 1, Position: at.Mul(float32(density)), Buttons: buttons, Time: time.Second})
						h.frame()
						assertRemoteKeyboardOpen(t, s, h)
					}
				}
				h.router.Queue(key.EditEvent{Text: "中文abc123"})
				h.frame()
				if len(s.screen.input.(*recordedInput).q) == 0 {
					t.Fatal("keyboard focus no longer accepts text")
				}
			})
		}
	}
}

func TestRemoteKeyboardStaysOpenAcrossPanelsAndModeSwitches(t *testing.T) {
	s, h := retentionHarness(t, 1)
	for _, panel := range []string{"Input mode", "Display settings", "Zoom"} {
		tapToolbarControl(t, h, panel)
		assertRemoteKeyboardOpen(t, s, h)
		// A press outside dismisses the popover, not the software keyboard.
		for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
			h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(1050, 220), Time: time.Second})
			h.frame()
			assertRemoteKeyboardOpen(t, s, h)
		}
		if s.panel != "" {
			t.Fatalf("%s did not dismiss", panel)
		}
	}
	for _, mode := range []string{"Touch mode", "Trackpad mode"} {
		tapToolbarControl(t, h, "Input mode")
		tapToolbarControl(t, h, mode)
		assertRemoteKeyboardOpen(t, s, h)
	}
	for _, action := range []string{"Show connection information", "Hide connection information", "Hide toolbar", "Show toolbar", "Refresh screen"} {
		tapToolbarControl(t, h, action)
		assertRemoteKeyboardOpen(t, s, h)
	}
}

func TestRemoteKeyboardCanStillBeExplicitlyClosed(t *testing.T) {
	for _, button := range []string{"Hide keyboard", "Disconnect"} {
		t.Run(button, func(t *testing.T) {
			s, h := retentionHarness(t, 1)
			tapToolbarControl(t, h, button)
			if button != "Disconnect" && s.screen.keyboard {
				t.Fatal("hide button left keyboard open")
			}
			if state := h.router.TextInputState(); state == input.TextInputOpen {
				t.Fatal("retention reopened an explicitly hidden keyboard")
			}
			if button == "Disconnect" && s.a.sess != nil {
				t.Fatal("disconnect failed")
			}
		})
	}
}

func TestLibraryEditorDoesNotInheritRemoteKeyboardRetention(t *testing.T) {
	s, h := retentionHarness(t, 1)
	tapToolbarControl(t, h, "Disconnect")
	h.size, h.metric = image.Pt(1194, 834), unit.Metric{PxPerDp: 1, PxPerSp: 1}
	h.frame()
	h.click(t, "New Connection", semantic.Button)
	h.typeIn(t, "Name", "synthetic name")
	if s.a.editor == nil || s.a.editor.c.Name != "synthetic name" {
		t.Fatal("remote retention stole editor input")
	}
}

func TestNativeKeyboardRetentionPolicyLeavesAppEditorsAndDisconnectAlone(t *testing.T) {
	s, h := retentionHarness(t, 1)
	if !s.a.softwareKeyboardActive {
		t.Fatal("remote keyboard policy not active")
	}
	var policy bool = true
	s.a.softwareKeyboard = func(active bool) { policy = active }
	s.a.openEditor(connection.Profile{Proto: connection.ProtocolMac})
	// App dialogs, unlike remote chrome/popovers, own their own editor focus.
	h.frame()
	if policy || s.a.softwareKeyboardActive {
		t.Fatal("remote keyboard retention leaked into an app dialog")
	}
	h.typeIn(t, "Name", "synthetic name")
	if s.a.editor.c.Name != "synthetic name" {
		t.Fatal("remote screen stole the modal editor's text")
	}
	s.a.closeEditor()
	h.frame()
	if !policy || !s.a.softwareKeyboardActive {
		t.Fatal("closing the app dialog did not restore remote keyboard ownership")
	}
	tapToolbarControl(t, h, "Disconnect")
	if policy || s.a.softwareKeyboardActive {
		t.Fatal("disconnect kept native remote composition policy active")
	}
}

func TestKeyboardRetentionDoesNotGrabTwoFingerViewportOrRemoteScroll(t *testing.T) {
	s, h := retentionHarness(t, 1)
	sendSwipe := func() {
		t.Helper()
		for i, ev := range []pointer.Event{
			{Kind: pointer.Press, PointerID: 1, Position: f32.Pt(700, 150)},
			{Kind: pointer.Press, PointerID: 2, Position: f32.Pt(900, 150)},
			{Kind: pointer.Move, PointerID: 1, Position: f32.Pt(700, 230)},
			{Kind: pointer.Move, PointerID: 2, Position: f32.Pt(900, 230)},
			{Kind: pointer.Release, PointerID: 1, Position: f32.Pt(700, 230)},
			{Kind: pointer.Release, PointerID: 2, Position: f32.Pt(900, 230)},
		} {
			ev.Source, ev.Time = pointer.Touch, time.Second+time.Duration(i)*20*time.Millisecond
			h.router.Queue(ev)
			h.frame()
		}
	}
	input := s.screen.input.(*recordedInput)
	input.q = nil
	before, scale := s.screen.keyboardOffset, s.screen.scale
	sendSwipe()
	if s.screen.keyboardOffset != before+80 || s.screen.scale != scale || len(input.q) != 0 {
		t.Fatalf("retention interfered with local keyboard viewport pan: offset=%v before=%v scale=%v input=%+v", s.screen.keyboardOffset, before, s.screen.scale, input.q)
	}
	assertRemoteKeyboardOpen(t, s, h)
	tapToolbarControl(t, h, "Hide keyboard")
	h.size.Y = 834
	h.frame()
	sendSwipe()
	wheels := 0
	for _, ev := range input.q {
		if ev.buttons&rfb.ButtonWheelUp != 0 {
			wheels++
		}
		if ev.buttons&(rfb.ButtonLeft|rfb.ButtonRight) != 0 {
			t.Fatal("retention's parent hit area turned scrolling into clicks")
		}
	}
	if wheels == 0 {
		t.Fatal("retention's parent hit area swallowed remote scrolling")
	}
}
