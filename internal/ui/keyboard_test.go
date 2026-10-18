package ui

import (
	"image"
	"reflect"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/key"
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
