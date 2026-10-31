package ui

import (
	"reflect"
	"testing"

	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/mirage/internal/rfb"
)

func TestWindowsEnglishCommitWithOrWithoutKeyDown(t *testing.T) {
	for _, rawDown := range []bool{false, true} {
		s, h := keyboardHarness(t)
		s.textEvents, s.windowsText, s.textInput = false, true, &remoteTextInput{}
		// Native events may arrive in separate rendered frames.
		var events []event.Event
		if rawDown {
			events = append(events, key.Event{Name: "A", State: key.Press})
		}
		events = append(events, key.EditEvent{Text: "a"}, key.Event{Name: "A", State: key.Release})
		for _, ev := range events {
			h.router.Queue(ev)
			h.frame()
		}
		want := []inputEvent{{isKey: true, sym: 'a', down: true}, {isKey: true, sym: 'a'}}
		if got := s.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
			t.Fatalf("rawDown=%v: character lost or duplicated: %+v", rawDown, got)
		}
	}
}

func TestWindowsShortcutReleaseSurvivesModifierChange(t *testing.T) {
	s, h := keyboardHarness(t)
	s.textEvents, s.windowsText, s.textInput = false, true, &remoteTextInput{}
	for _, ev := range []key.Event{
		{Name: key.NameCtrl, Modifiers: key.ModCtrl, State: key.Press},
		{Name: "C", Modifiers: key.ModCtrl, State: key.Press},
		{Name: key.NameCtrl, State: key.Release},
		{Name: "C", State: key.Release},
	} {
		h.router.Queue(ev)
		h.frame()
	}
	want := []inputEvent{{isKey: true, sym: rfb.XKControlL, down: true}, {isKey: true, sym: 'c', down: true}, {isKey: true, sym: rfb.XKControlL}, {isKey: true, sym: 'c'}}
	if got := s.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
		t.Fatalf("shortcut changed or became stuck: %+v", got)
	}
}
