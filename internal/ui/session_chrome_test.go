package ui

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/core"
)

func TestLongSessionMessageDoesNotCoverToolbarOrKeyboard(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{1194, 430}, {390, 600}, {640, 280}} {
			for _, edge := range []toolbarEdge{toolbarTop, toolbarRight, toolbarBottom, toolbarLeft} {
				s, h := retentionHarness(t, density)
				s.barEdge = edge
				s.notice = strings.Repeat("A long connection error with diagnostic details. ", 40)
				h.size = size.Mul(density)
				h.frame()
				message := h.control(t, "Session message", semantic.Unknown)
				dock := h.control(t, "Keyboard extensions", semantic.Unknown)
				close := h.control(t, "Dismiss session message", semantic.Button)
				barName, barClass := "Session toolbar", semantic.Unknown
				if hasSessionControl(h, "Show toolbar") {
					barName, barClass = "Show toolbar", semantic.Button
				}
				bar := h.control(t, barName, barClass)
				if message.Dy() > 96*density || !message.In(image.Rectangle{Max: h.size}) || message.Overlaps(bar) || message.Overlaps(dock) || !close.In(message) {
					t.Fatalf("message obstructs controls: message=%v bar=%v dock=%v close=%v", message, bar, dock, close)
				}
				tapToolbarControl(t, h, "Dismiss session message")
				if s.notice != "" {
					t.Fatal("message cannot be dismissed")
				}
				assertRemoteKeyboardOpen(t, s, h)
			}
		}
	}
}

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

func TestPendingKeyboardRequestWaitsForWindowActivation(t *testing.T) {
	s, h := retentionHarness(t, 1)
	h.afterFrame = nil
	window := &keyboardFocusWindow{focused: false}
	restore := core.SetCurrentWindow(window)
	defer restore()
	h.frame()
	h.router.TextInputState()
	// Reconnecting or changing the dock while inactive can queue a new request.
	s.screen.focusKeyboard()
	h.frame()
	if state := h.router.TextInputState(); state == input.TextInputOpen || !s.screen.kbdPending {
		t.Fatalf("inactive window consumed the pending keyboard request: state=%v pending=%v", state, s.screen.kbdPending)
	}
	window.focused = true
	h.frame()
	if state := h.router.TextInputState(); state != input.TextInputOpen || s.screen.kbdPending {
		t.Fatalf("activation failed to apply the pending request: state=%v pending=%v", state, s.screen.kbdPending)
	}
	assertRemoteKeyboardOpen(t, s, h)
}

func TestExpandedKeyboardReopensWhenNativeFocusTagWasRetained(t *testing.T) {
	for _, textEvents := range []bool{false, true} {
		t.Run(fmt.Sprint(textEvents), func(t *testing.T) {
			s, h := retentionHarness(t, 1)
			h.afterFrame = nil
			s.screen.textEvents = textEvents
			window := &keyboardFocusWindow{focused: false}
			restore := core.SetCurrentWindow(window)
			defer restore()
			h.frame()
			h.router.TextInputState()
			window.focused = true
			h.frame()
			if state := h.router.TextInputState(); state != input.TextInputOpen {
				t.Fatalf("activation did not reopen the native keyboard: %v", state)
			}
			assertRemoteKeyboardOpen(t, s, h)
		})
	}
}

func TestExpandedKeyboardRestoresOnNativeViewportChange(t *testing.T) {
	for _, textEvents := range []bool{false, true} {
		t.Run(fmt.Sprint(textEvents), func(t *testing.T) {
			s, h := retentionHarness(t, 1)
			h.afterFrame = nil
			s.screen.textEvents = textEvents
			for _, size := range []image.Point{{1194, 834}, {834, 400}, {834, 1194}} {
				h.router.TextInputState()
				h.size = size
				h.frame()
				if state := h.router.TextInputState(); state != input.TextInputOpen {
					t.Fatalf("viewport %v did not restore expanded keyboard: %v", size, state)
				}
				assertRemoteKeyboardOpen(t, s, h)
				h.frame()
				if state := h.router.TextInputState(); state != input.TextInputKeep {
					t.Fatalf("unchanged viewport repeated native keyboard request: %v", state)
				}
			}
			tapToolbarControl(t, h, "Hide keyboard")
			h.router.TextInputState()
			h.size = image.Pt(1194, 834)
			h.frame()
			if s.screen.keyboard || h.router.TextInputState() == input.TextInputOpen {
				t.Fatal("viewport change reopened an explicitly hidden keyboard")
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
					if (size.X < 504 || size.Y < 400) && card.Dy() > 48*density {
						t.Fatalf("small viewport retained the full information card: %v", card)
					}
					assertRemoteKeyboardOpen(t, s, h)
				})
			}
		}
	}
}

func TestNarrowShortToolbarKeepsToggleVisible(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.showFn = true
	h.size = image.Pt(320, 220)
	h.frame()
	tapToolbarControl(t, h, "Show toolbar")
	bar := h.control(t, "Session toolbar", semantic.Unknown)
	info := h.control(t, "Show connection information", semantic.Button)
	dock := h.control(t, "Keyboard extensions", semantic.Unknown)
	if !bar.In(image.Rectangle{Max: h.size}) || !info.In(bar) || bar.Overlaps(dock) {
		t.Fatalf("short toolbar obscures information or keyboard: bar=%v info=%v dock=%v", bar, info, dock)
	}
	if bounds := h.control(t, "Hide toolbar", semantic.Button); !bounds.In(bar) || bounds.Dx() < 44 || bounds.Dy() < 44 {
		t.Fatalf("pinned toolbar toggle is unreachable: %v", bounds)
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

func TestLandscapeIMELeavesKeyboardControlsAboveFloatingChrome(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.showInfo = true
	for _, height := range []int{100, 130, 134, 137} {
		h.size = image.Pt(640, height)
		h.frame()
		for _, name := range []string{"Show toolbar", "Session toolbar", "Connection information", "Hide connection information"} {
			if hasSessionControl(h, name) {
				t.Fatalf("%s covers the key dock in a %d dp viewport", name, height)
			}
		}
		if bounds := h.control(t, "Hide keyboard", semantic.Button); !bounds.In(image.Rectangle{Max: h.size}) {
			t.Fatalf("keyboard cannot be closed: %v", bounds)
		}
		assertRemoteKeyboardOpen(t, s, h)
	}
	h.size = image.Pt(640, 400)
	h.frame()
	if !hasSessionControl(h, "Connection information") || !hasSessionControl(h, "Session toolbar") {
		t.Fatal("growing the viewport did not restore the chrome")
	}
	assertRemoteKeyboardOpen(t, s, h)
}

func TestCompactPanelsStayAboveExpandedKeyboard(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{390, 360}, {600, 280}, {320, 220}} {
			for _, panel := range []struct{ id, name string }{{"input", "Input mode panel"}, {"display", "Display settings panel"}, {"zoom", "Zoom panel"}} {
				t.Run(fmt.Sprintf("%v/%s/%dx", size, panel.id, density), func(t *testing.T) {
					s, h := retentionHarness(t, density)
					s.showNumbers, s.showFn = true, true
					h.size = size.Mul(density)
					h.frame()
					s.panel = panel.id
					h.frame()
					bounds := h.control(t, panel.name, semantic.Unknown)
					dock := h.control(t, "Keyboard extensions", semantic.Unknown)
					if !bounds.In(image.Rectangle{Max: h.size}) || bounds.Overlaps(dock) {
						t.Fatalf("panel covers keyboard controls: panel=%v dock=%v", bounds, dock)
					}
					assertRemoteKeyboardOpen(t, s, h)
				})
			}
		}
	}
}

func TestCompactInputPanelCanScrollToModeWithoutHidingKeyboard(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.showFn = true
	h.size = image.Pt(600, 280)
	h.frame()
	s.panel = "input"
	h.frame()
	panel := h.control(t, "Input mode panel", semantic.Unknown)
	for attempt := 0; attempt < 6; attempt++ {
		if hasSessionControl(h, "Touch mode") {
			if bounds := h.control(t, "Touch mode", semantic.Button); bounds.In(panel) {
				tapToolbarControl(t, h, "Touch mode")
				if s.screen.mode != modeTouch || s.panel != "" {
					t.Fatal("scrolled mode control did not activate")
				}
				assertRemoteKeyboardOpen(t, s, h)
				return
			}
		}
		at := f32.Pt(float32(panel.Min.X+panel.Dx()/2), float32(panel.Min.Y+panel.Dy()/2))
		h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, 50)})
		h.frame()
	}
	t.Fatal("compact panel cannot scroll to Touch mode")
}

func TestSessionPanelsAvoidKeyboardAtEveryToolbarEdge(t *testing.T) {
	for _, size := range []image.Point{{1194, 834}, {834, 600}, {600, 500}} {
		for _, edge := range []toolbarEdge{toolbarTop, toolbarRight, toolbarBottom, toolbarLeft} {
			for _, panel := range []struct{ id, name string }{{"input", "Input mode panel"}, {"display", "Display settings panel"}, {"zoom", "Zoom panel"}} {
				t.Run(fmt.Sprintf("%v/%v/%s", size, edge, panel.id), func(t *testing.T) {
					s, h := retentionHarness(t, 1)
					h.size = size
					s.barEdge, s.barPlaced, s.barPosition = edge, true, f32.Pt(float32(size.X)/2, float32(size.Y)-250)
					s.showNumbers, s.showFn = true, true
					h.frame()
					if hasSessionControl(h, "Show toolbar") {
						tapToolbarControl(t, h, "Show toolbar")
					}
					s.panel = panel.id
					h.frame()
					bounds := h.control(t, panel.name, semantic.Unknown)
					dock := h.control(t, "Keyboard extensions", semantic.Unknown)
					if !bounds.In(image.Rectangle{Max: h.size}) || bounds.Overlaps(dock) {
						t.Fatalf("panel covers keyboard: panel=%v dock=%v", bounds, dock)
					}
					assertRemoteKeyboardOpen(t, s, h)
				})
			}
		}
	}
}
