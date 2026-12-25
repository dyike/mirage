package ui

import (
	"image"
	"reflect"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func keyboardHarness(t *testing.T) (*screen, *appHarness) {
	t.Helper()
	a := testApp(t)
	screen := touchScreen()
	a.sess = &sessionView{a: a, hideBar: true, conn: connection.Profile{Name: "Mac", Proto: connection.ProtocolMac, Quality: connection.QualityAuto}, screen: screen, size: image.Pt(1024, 768), rateAt: time.Now()}
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	harness.click(t, "Keyboard", semantic.Button)
	if !harness.router.Source().Focused(screen) {
		t.Fatal("remote screen is not focused")
	}
	screen.input.(*recordedInput).q = nil
	return screen, harness
}

func TestHardwareKeyboardDoesNotDuplicateText(t *testing.T) {
	for _, splitFrames := range []bool{false, true} {
		name := "same frame"
		if splitFrames {
			name = "separate frames"
		}
		t.Run(name, func(t *testing.T) {
			screen, harness := keyboardHarness(t)
			screen.textEvents = false
			for range 2 {
				events := []event.Event{
					key.EditEvent{Text: "a"},
					key.Event{Name: "A", State: key.Press},
					key.Event{Name: "A", State: key.Release},
				}
				if splitFrames {
					for _, input := range events {
						harness.router.Queue(input)
						harness.frame()
					}
				} else {
					harness.router.Queue(events...)
					harness.frame()
				}
			}
			want := []inputEvent{
				{isKey: true, sym: 'a', down: true},
				{isKey: true, sym: 'a'},
				{isKey: true, sym: 'a', down: true},
				{isKey: true, sym: 'a'},
			}
			if !reflect.DeepEqual(screen.input.(*recordedInput).q, want) {
				t.Fatalf("two keystrokes should send two key pairs: %+v", screen.input.(*recordedInput).q)
			}
		})
	}
}

func TestPhysicalNavigationKeysReachRemote(t *testing.T) {
	for _, textEvents := range []bool{false, true} {
		for _, tc := range []struct {
			name key.Name
			sym  uint32
		}{
			{key.NameLeftArrow, rfb.XKLeft}, {key.NameRightArrow, rfb.XKRight}, {key.NameUpArrow, rfb.XKUp}, {key.NameDownArrow, rfb.XKDown},
			{key.NameHome, rfb.XKHome}, {key.NameEnd, rfb.XKEnd}, {key.NamePageUp, rfb.XKPageUp}, {key.NamePageDown, rfb.XKPageDown},
			{key.NameDeleteForward, rfb.XKDelete}, {key.NameDeleteBackward, rfb.XKBackSpace}, {key.NameTab, rfb.XKTab},
		} {
			for _, mods := range []key.Modifiers{0, key.ModShift, key.ModCtrl, key.ModAlt, key.ModCommand, key.ModSuper} {
				s, h := keyboardHarness(t)
				s.textEvents = textEvents
				down := key.Event{Name: tc.name, State: key.Press, Modifiers: mods}
				if tc.name == key.NameLeftArrow || tc.name == key.NameRightArrow || tc.name == key.NameUpArrow || tc.name == key.NameDownArrow || tc.name == key.NameTab {
					h.router.Queue(input.SystemEvent{Event: down}, input.SystemEvent{Event: down})
				} else {
					h.router.Queue(down, down)
				}
				h.router.Queue(key.Event{Name: tc.name, State: key.Release, Modifiers: mods})
				h.frame()
				want := []inputEvent{{isKey: true, sym: tc.sym, down: true}, {isKey: true, sym: tc.sym, down: true}, {isKey: true, sym: tc.sym}}
				if got := s.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
					t.Fatalf("text=%v key=%q modifiers=%v: %v", textEvents, tc.name, mods, got)
				}
				if !h.router.Source().Focused(s) {
					t.Fatal("navigation moved focus away from remote")
				}
			}
		}
	}
}

func TestHardwareKeyboardPreservesModifiersAndRepeat(t *testing.T) {
	screen, harness := keyboardHarness(t)
	screen.textEvents = false
	harness.router.Queue(
		key.Event{Name: key.NameShift, State: key.Press, Modifiers: key.ModShift},
		key.EditEvent{Text: "A"},
		key.Event{Name: "A", State: key.Press, Modifiers: key.ModShift},
		key.EditEvent{Text: "A"},
		key.Event{Name: "A", State: key.Press, Modifiers: key.ModShift},
		key.Event{Name: key.NameShift, State: key.Release},
		key.Event{Name: "A", State: key.Release},
		key.Event{Name: key.NameSuper, State: key.Press, Modifiers: key.ModSuper},
		key.Event{Name: "C", State: key.Press, Modifiers: key.ModSuper},
		key.Event{Name: "C", State: key.Release, Modifiers: key.ModSuper},
		key.Event{Name: key.NameSuper, State: key.Release},
	)
	harness.frame()
	want := []inputEvent{
		{isKey: true, sym: rfb.XKShiftL, down: true},
		{isKey: true, sym: 'A', down: true},
		{isKey: true, sym: 'A', down: true},
		{isKey: true, sym: rfb.XKShiftL},
		{isKey: true, sym: 'A'},
		{isKey: true, sym: rfb.XKSuperL, down: true},
		{isKey: true, sym: 'c', down: true},
		{isKey: true, sym: 'c'},
		{isKey: true, sym: rfb.XKSuperL},
	}
	if !reflect.DeepEqual(screen.input.(*recordedInput).q, want) {
		t.Fatalf("modifiers, repeat or key release changed: %+v", screen.input.(*recordedInput).q)
	}
}

func TestMobileKeyboardTypesText(t *testing.T) {
	screen, harness := keyboardHarness(t)
	screen.textEvents = true
	harness.router.Queue(key.EditEvent{Text: "aaA"})
	harness.frame()
	want := []inputEvent{
		{isKey: true, sym: 'a', down: true},
		{isKey: true, sym: 'a'},
		{isKey: true, sym: 'a', down: true},
		{isKey: true, sym: 'a'},
		{isKey: true, sym: rfb.XKShiftL, down: true},
		{isKey: true, sym: 'A', down: true},
		{isKey: true, sym: 'A'},
		{isKey: true, sym: rfb.XKShiftL},
	}
	if !reflect.DeepEqual(screen.input.(*recordedInput).q, want) {
		t.Fatalf("mobile text input changed: %+v", screen.input.(*recordedInput).q)
	}
}

func TestMobileTextKeepsPhysicalShiftHeld(t *testing.T) {
	screen, harness := keyboardHarness(t)
	screen.textEvents = true
	harness.router.Queue(
		key.Event{Name: key.NameShift, State: key.Press, Modifiers: key.ModShift},
		key.EditEvent{Text: "A"},
	)
	harness.frame()
	want := []inputEvent{
		{isKey: true, sym: rfb.XKShiftL, down: true},
		{isKey: true, sym: 'A', down: true},
		{isKey: true, sym: 'A'},
	}
	if got := screen.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
		t.Fatalf("committed text released the held physical Shift: %+v", got)
	}
}

func TestMacQuitShortcutFromSoftwareKeyBar(t *testing.T) {
	screen, harness := keyboardHarness(t)
	screen.textEvents = true
	harness.click(t, "⌘", semantic.Button)
	harness.router.Queue(key.EditEvent{Text: "q"})
	harness.frame()
	want := []inputEvent{
		{isKey: true, sym: rfb.XKSuperL, down: true},
		{isKey: true, sym: 'q', down: true},
		{isKey: true, sym: 'q'},
		{isKey: true, sym: rfb.XKSuperL},
	}
	if got := screen.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
		t.Fatalf("Command-Q shortcut was not forwarded once: %+v", got)
	}
	if screen.latched(rfb.XKSuperL) || !screen.keyboard || !harness.router.Source().Focused(screen) {
		t.Fatal("shortcut left Command latched or dismissed the remote keyboard")
	}
}

func TestMacModifierIconsKeepKeyMappingAndFocus(t *testing.T) {
	for _, test := range []struct {
		label string
		sym   uint32
	}{{"Control", rfb.XKControlL}, {"Option", rfb.XKAltL}} {
		t.Run(test.label, func(t *testing.T) {
			screen, h := keyboardHarness(t)
			screen.textEvents = true
			if test.label == "Option" {
				openDockMore(t, h)
				if !h.control(t, test.label, semantic.Button).In(h.control(t, "Common keys", semantic.Unknown)) {
					t.Fatal("Option should remain in the wide main row")
				}
			}
			bounds := h.control(t, test.label, semantic.Button)
			if bounds.Dx() < dockTouchSize || bounds.Dy() != dockTouchSize {
				t.Fatalf("modifier touch target became too small: %v", bounds)
			}
			h.click(t, test.label, semantic.Button)
			if !screen.latched(test.sym) || !h.router.Source().Focused(screen) {
				t.Fatal("modifier icon did not latch its key or stole keyboard focus")
			}
			h.router.Queue(key.EditEvent{Text: "a"})
			h.frame()
			want := []inputEvent{
				{isKey: true, sym: test.sym, down: true},
				{isKey: true, sym: 'a', down: true},
				{isKey: true, sym: 'a'},
				{isKey: true, sym: test.sym},
			}
			if got := screen.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
				t.Fatalf("modifier icon changed its remote key mapping: %+v", got)
			}
			if screen.latched(test.sym) || !screen.keyboard || !h.router.Source().Focused(screen) {
				t.Fatal("modifier was not released or keyboard focus was lost")
			}
			h.click(t, test.label, semantic.Button)
			h.click(t, test.label, semantic.Button)
			if !screen.locked(test.sym) {
				t.Fatal("double-tapping the modifier did not lock it")
			}
			h.click(t, test.label, semantic.Button)
			if screen.latched(test.sym) || screen.locked(test.sym) {
				t.Fatal("third tap did not release locked modifier")
			}
		})
	}
}

func TestIPadKeyboardLayoutScrollsInsteadOfRescaling(t *testing.T) {
	a := testApp(t)
	screen := touchScreen()
	screen.keyboardPanning = true
	screen.uiW, screen.uiH = 2048, 1536
	screen.click(rfb.ButtonLeft, f32.Pt(1000, 1200))
	a.sess = &sessionView{a: a, hideBar: true, screen: screen, size: image.Pt(2048, 1536), rateAt: time.Now(), keyboardCollapsed: true}
	h := &appHarness{root: el.Root(a), size: image.Pt(1024, 768)}
	h.frame()
	before := screen.scale
	h.click(t, "Keyboard", semantic.Button)
	h.size.Y = 400
	h.frame()
	if screen.scale != before || screen.origin.Y != float32(screen.keyboardBar.Min.Y-12-24-600) {
		t.Fatalf("layout shrank the remote image: scale=%v before=%v origin=%v", screen.scale, before, screen.origin)
	}
	h.click(t, "Hide keyboard", semantic.Button)
	wantCanvas := image.Pt(1024, 768)
	for _, height := range []int{400, 550, 700, 768} {
		h.size.Y = height
		h.frame()
		if screen.canvas != wantCanvas || screen.keyboardFocusPadding != 0 || screen.scale != before {
			t.Fatalf("keyboard dismissal used a transient size at height %d: canvas=%v scale=%v", height, screen.canvas, screen.scale)
		}
	}
	h.click(t, "Keyboard", semantic.Button)
	h.size.Y = 400
	h.frame()
	if screen.canvas != image.Pt(1024, 768) || screen.scale != before {
		t.Fatalf("reopening from the function keys changed the typing scale: %v", screen.scale)
	}
	h.click(t, "Collapse key bar", semantic.Button)
	h.size.Y = 768
	h.frame()
	if screen.scale != before || screen.origin.Y != 0 {
		t.Fatalf("keyboard dismissal did not restore the picture: %v %v", screen.scale, screen.origin)
	}
}

func TestIPadKeyboardSwipeThroughLayoutKeepsFocusAndScale(t *testing.T) {
	for name, mode := range map[string]pointerMode{"trackpad": modeTrackpad, "touch": modeTouch} {
		t.Run(name, func(t *testing.T) {
			a := testApp(t)
			s := touchScreen()
			s.mode, s.keyboardPanning = mode, true
			s.uiW, s.uiH = 2048, 1536
			a.sess = &sessionView{a: a, hideBar: true, screen: s, size: image.Pt(2048, 1536), rateAt: time.Now()}
			h := &appHarness{root: el.Root(a), size: image.Pt(1024, 768)}
			h.frame()
			h.click(t, "Keyboard", semantic.Button)
			h.size.Y = 400
			h.frame()
			before := s.keyboardOffset
			input := s.input.(*recordedInput)
			input.q = nil
			send := func(kind pointer.Kind, id pointer.ID, x, y float32, at time.Duration) {
				// Native drivers queue Move; the router synthesizes Drag for
				// an already-pressed touch before delivering it to the widget.
				if kind == pointer.Drag {
					kind = pointer.Move
				}
				h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: id, Position: f32.Pt(x, y), Time: at})
				h.frame()
			}
			send(pointer.Press, 1, 300, 130, time.Second)
			send(pointer.Press, 2, 500, 130, time.Second+10*time.Millisecond)
			send(pointer.Drag, 1, 300, 30, time.Second+20*time.Millisecond)
			send(pointer.Drag, 2, 500, 30, time.Second+21*time.Millisecond)
			send(pointer.Release, 1, 300, 30, time.Second+30*time.Millisecond)
			send(pointer.Release, 2, 500, 30, time.Second+31*time.Millisecond)
			if s.keyboardOffset != before-100 || s.scale != 0.5 || len(input.q) != 0 {
				t.Fatalf("layout swallowed or redirected local swipe: offset=%v scale=%v input=%+v", s.keyboardOffset, s.scale, input.q)
			}
			// Fill mode also supports the one-finger scrollbar.
			s.setDisplayMode(displayFill)
			send(pointer.Press, 3, 1002, 220, 2*time.Second)
			send(pointer.Drag, 3, 1002, 60, 2*time.Second+20*time.Millisecond)
			send(pointer.Release, 3, 1002, 60, 2*time.Second+30*time.Millisecond)
			if s.keyboardOffset != 0 || s.keyboardScroll.active || s.refocusing || !h.router.Source().Focused(s) || len(input.q) != 0 {
				t.Fatalf("scrollbar failed to pan locally or lost keyboard focus: offset=%v focus=%v input=%+v", s.keyboardOffset, h.router.Source().Focused(s), input.q)
			}
		})
	}
}

func TestRemoteInputMethodCaptureScope(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		t.Run(map[bool]string{false: "desktop", true: "mobile"}[mobile], func(t *testing.T) {
			captured := false
			capture := func(active bool) { captured = active }
			a := testApp(t)
			a.keyboardCapture = capture
			screen := touchScreen()
			screen.clipboard, screen.textEvents, screen.keyboardCapture = false, mobile, capture
			a.sess = &sessionView{a: a, hideBar: true, conn: connection.Profile{Name: "Mac", Proto: connection.ProtocolMac}, screen: screen, size: image.Pt(1024, 768), rateAt: time.Now()}
			harness := &appHarness{root: el.Root(a)}
			harness.frame()
			position := f32.Pt(400, 400)
			click := func() {
				harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: position, Buttons: pointer.ButtonPrimary}, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: position})
				harness.frame()
			}
			click()
			if captured != !mobile {
				t.Fatalf("remote focus captured the wrong input mode: captured=%v mobile=%v", captured, mobile)
			}
			harness.router.Queue(key.FocusEvent{Focus: false})
			harness.frame()
			if captured {
				t.Fatal("window focus loss did not restore the local input method")
			}
			click()
			a.disconnect()
			if captured {
				t.Fatal("disconnect did not restore the local input method")
			}
			harness.frame()
			harness.newConnection(t)
			harness.typeIn(t, "Name", "书房 Mac")
			if captured || a.editor.c.Name != "书房 Mac" {
				t.Fatal("remote input capture affected local form text entry")
			}
		})
	}
}

func TestLinuxDelayedShortcutReleaseDoesNotPressCommandAgain(t *testing.T) {
	s := touchScreen()
	s.syncDesktopMods, s.windowsKeyboard = true, false
	for _, ev := range []key.Event{
		{Name: key.NameSuper, State: key.Press},
		{Name: "V", State: key.Press, Modifiers: key.ModSuper},
		{Name: key.NameSuper, State: key.Release},
		// Omarchy sends the synthetic V release with the original modifiers.
		{Name: "V", State: key.Release, Modifiers: key.ModSuper},
		{Name: key.NameAlt, State: key.Press},
		{Name: key.NameAlt, State: key.Release},
	} {
		s.key(ev)
	}
	want := []inputEvent{
		{isKey: true, sym: rfb.XKSuperL, down: true},
		{isKey: true, sym: 'v', down: true},
		{isKey: true, sym: rfb.XKSuperL},
		{isKey: true, sym: 'v'},
		{isKey: true, sym: rfb.XKAltL, down: true},
		{isKey: true, sym: rfb.XKAltL},
	}
	if got := s.input.(*recordedInput).q; !reflect.DeepEqual(got, want) || len(s.keys.down) != 0 {
		t.Fatalf("events = %+v, still held = %v", got, s.keys.down)
	}
}
