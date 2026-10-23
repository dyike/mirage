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
	"github.com/dyike/keel/ui/core"
)

type keyboardFocusWindow struct {
	core.WindowControls
	focused bool
}

func (w *keyboardFocusWindow) Focused() bool { return w.focused }

func TestExpandedKeyboardWaitsForWindowActivation(t *testing.T) {
	for _, textEvents := range []bool{false, true} {
		t.Run(fmt.Sprint(textEvents), func(t *testing.T) {
			s, h := retentionHarness(t, 1)
			s.screen.textEvents = textEvents
			capture := false
			s.screen.keyboardCapture = func(active bool) { capture = active }
			window := &keyboardFocusWindow{focused: true}
			restore := core.SetCurrentWindow(window)
			defer restore()
			h.frame()
			window.focused = false
			h.router.Queue(key.FocusEvent{Focus: false})
			h.frame()
			if capture || s.a.softwareKeyboardActive || s.screen.refocusing || !s.screen.keyboard {
				t.Fatal("inactive window reclaimed input or forgot the expanded keyboard")
			}
			window.focused = true
			h.router.Queue(key.FocusEvent{Focus: true})
			h.frame()
			assertRemoteKeyboardOpen(t, s, h)
			if capture == textEvents || s.a.softwareKeyboardActive != textEvents {
				t.Fatal("window activation failed to restore the correct input policy")
			}
		})
	}
}

func TestExpandedKeyboardRetainsFocusWithDesktopAndMobileInput(t *testing.T) {
	for _, textEvents := range []bool{false, true} {
		for _, density := range []int{1, 2} {
			t.Run(fmt.Sprintf("text=%v/%dx", textEvents, density), func(t *testing.T) {
				s, h := retentionHarness(t, density)
				s.screen.textEvents = textEvents
				h.frame()
				for _, source := range []pointer.Source{pointer.Mouse, pointer.Touch} {
					// Empty space belongs to the root's focus-clearing handler.
					for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
						buttons := pointer.Buttons(0)
						if source == pointer.Mouse && kind == pointer.Press {
							buttons = pointer.ButtonPrimary
						}
						h.router.Queue(pointer.Event{Kind: kind, Source: source, PointerID: 1, Position: f32.Pt(900, 230).Mul(float32(density)), Buttons: buttons, Time: time.Second})
						h.frame()
						assertRemoteKeyboardOpen(t, s, h)
					}
				}
				for _, action := range []string{"Show connection information", "Hide connection information", "Hide toolbar", "Show toolbar", "Refresh screen"} {
					tapToolbarControl(t, h, action)
					assertRemoteKeyboardOpen(t, s, h)
				}
				input := s.screen.input.(*recordedInput)
				input.q = nil
				if textEvents {
					h.router.Queue(key.EditEvent{Text: "a"})
				} else {
					h.router.Queue(key.Event{Name: "A", State: key.Press}, key.Event{Name: "A", State: key.Release})
				}
				h.frame()
				if len(input.q) != 2 || input.q[0].sym != 'a' || !input.q[0].down || input.q[1].down {
					t.Fatalf("retained keyboard lost or duplicated input: %+v", input.q)
				}
				if s.a.softwareKeyboardActive != textEvents {
					t.Fatal("desktop key dock activated native software composition policy")
				}
				tapToolbarControl(t, h, "Hide keyboard")
				if s.screen.keyboard {
					t.Fatal("retention ignored explicit keyboard close")
				}
			})
		}
	}
}

func TestCrampedViewportCompactsToolbarWithoutClosingKeyboard(t *testing.T) {
	s, h := retentionHarness(t, 1)
	tapToolbarControl(t, h, "Numbers")
	tapToolbarControl(t, h, "Function keys")
	h.size = image.Pt(600, 280)
	h.frame()
	if hasSessionControl(h, "Session toolbar") || !hasSessionControl(h, "Show toolbar") || s.hideBar {
		t.Fatal("short viewport did not temporarily compact the expanded toolbar")
	}
	assertRemoteKeyboardOpen(t, s, h)
	tapToolbarControl(t, h, "Show toolbar")
	h.frame()
	if !hasSessionControl(h, "Session toolbar") {
		t.Fatal("explicit expansion was immediately undone")
	}
	assertRemoteKeyboardOpen(t, s, h)
	h.size = image.Pt(1194, 834)
	h.frame()
	if !hasSessionControl(h, "Session toolbar") {
		t.Fatal("growing viewport did not restore toolbar")
	}
	tapToolbarControl(t, h, "Hide toolbar")
	h.size = image.Pt(834, 1194)
	h.frame()
	if hasSessionControl(h, "Session toolbar") || !s.hideBar {
		t.Fatal("rotation overrode the user's explicit toolbar collapse")
	}
}

func TestInformationCardStaysCompactAndClearOfEveryToolbarEdge(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{1194, 834}, {390, 600}, {600, 280}, {320, 360}} {
			for _, edge := range []toolbarEdge{toolbarTop, toolbarRight, toolbarBottom, toolbarLeft} {
				t.Run(fmt.Sprintf("%v/%v/%dx", size, edge, density), func(t *testing.T) {
					t.Setenv("MIRAGE_DIAGNOSTICS", "1")
					s, h := retentionHarness(t, density)
					s.barEdge, s.showInfo = edge, true
					s.showNumbers, s.showFn = true, true
					h.size = size.Mul(density)
					h.frame()
					if hasSessionControl(h, "Show toolbar") {
						tapToolbarControl(t, h, "Show toolbar")
					}
					card := h.control(t, "Connection information", semantic.Unknown)
					bar := h.control(t, "Session toolbar", semantic.Unknown)
					info := h.control(t, "Hide connection information", semantic.Button)
					dock := h.control(t, "Keyboard extensions", semantic.Unknown)
					if !card.In(image.Rectangle{Max: h.size}) || card.Dx() > 260*density || card.Dy() > 224*density || card.Overlaps(bar) || card.Overlaps(dock) || card.Overlaps(info) {
						t.Fatalf("information obscures controls or exceeds its size limit: card=%v bar=%v dock=%v info=%v", card, bar, dock, info)
					}
					assertRemoteKeyboardOpen(t, s, h)
				})
			}
		}
	}
}

func TestNarrowShortToolbarKeepsGripAndHideVisible(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.showFn = true
	h.size = image.Pt(320, 220)
	h.frame()
	tapToolbarControl(t, h, "Show toolbar")
	bar := h.control(t, "Session toolbar", semantic.Unknown)
	info := h.control(t, "Show connection information", semantic.Button)
	dock := h.control(t, "Keyboard extensions", semantic.Unknown)
	if !bar.In(image.Rectangle{Max: h.size}) || bar.Overlaps(info) || bar.Overlaps(dock) {
		t.Fatalf("short toolbar obscures information or keyboard: bar=%v info=%v dock=%v", bar, info, dock)
	}
	for _, name := range []string{"Move toolbar", "Hide toolbar"} {
		class := semantic.Button
		if name == "Move toolbar" {
			class = semantic.Unknown
		}
		if bounds := h.control(t, name, class); !bounds.In(bar) || bounds.Dx() < 44 || bounds.Dy() < 44 {
			t.Fatalf("pinned control %s is unreachable: %v", name, bounds)
		}
	}
	at := f32.Pt(float32(bar.Min.X+bar.Dx()/2), float32(bar.Min.Y+bar.Dy()/2))
	h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(300, 0)})
	h.frame()
	if refresh := h.control(t, "Refresh screen", semantic.Button); !refresh.In(bar) {
		t.Fatalf("scrolling did not expose the remaining toolbar actions: %v", refresh)
	}
	tapToolbarControl(t, h, "Refresh screen")
	tapToolbarControl(t, h, "Hide toolbar")
	assertRemoteKeyboardOpen(t, s, h)
	if len(s.screen.input.(*recordedInput).q) != 0 {
		t.Fatal("local toolbar controls sent remote input")
	}
}
