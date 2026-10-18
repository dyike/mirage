package ui

import (
	"image"
	"reflect"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

func keyboardHarness(t *testing.T) (*screen, *appHarness) {
	t.Helper()
	a := testApp(t)
	screen := touchScreen()
	a.sess = &sessionView{a: a, conn: connection.Profile{Name: "Mac", Proto: connection.ProtocolMac, Quality: connection.QualityAuto}, screen: screen, size: image.Pt(1024, 768), rateAt: time.Now()}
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

func TestRemoteInputMethodCaptureScope(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		t.Run(map[bool]string{false: "desktop", true: "mobile"}[mobile], func(t *testing.T) {
			captured := false
			capture := func(active bool) { captured = active }
			a := testApp(t)
			a.keyboardCapture = capture
			screen := touchScreen()
			screen.clipboard, screen.textEvents, screen.keyboardCapture = false, mobile, capture
			a.sess = &sessionView{a: a, conn: connection.Profile{Name: "Mac", Proto: connection.ProtocolMac}, screen: screen, size: image.Pt(1024, 768), rateAt: time.Now()}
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
			harness.click(t, "New Connection", semantic.Button)
			harness.typeIn(t, "Name", "书房 Mac")
			if captured || a.editor.c.Name != "书房 Mac" {
				t.Fatal("remote input capture affected local form text entry")
			}
		})
	}
}
