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

func TestWindowsControlShortcutsWithoutModifierEvents(t *testing.T) {
	for _, letter := range []key.Name{"C", "D", "Z"} {
		t.Run(string(letter), func(t *testing.T) {
			s, h := keyboardHarness(t)
			s.textEvents, s.windowsText, s.textInput = false, true, &remoteTextInput{}
			// Ctrl may already be held when the canvas receives focus, or an
			// IME may consume its standalone event. The character still carries
			// the modifier snapshot; the remote must receive a real Ctrl chord.
			for _, ev := range []key.Event{
				{Name: letter, Modifiers: key.ModCtrl, State: key.Press},
				{Name: letter, Modifiers: key.ModCtrl, State: key.Press},
				{Name: letter, Modifiers: key.ModCtrl, State: key.Release},
				{Name: key.NameReturn, State: key.Press},
				{Name: key.NameReturn, State: key.Release},
			} {
				h.router.Queue(ev)
				h.frame()
			}
			ch := uint32(letter[0] + 'a' - 'A')
			want := []inputEvent{
				{isKey: true, sym: rfb.XKControlL, down: true},
				{isKey: true, sym: ch, down: true},
				{isKey: true, sym: ch, down: true},
				{isKey: true, sym: ch},
				{isKey: true, sym: rfb.XKControlL},
				{isKey: true, sym: rfb.XKReturn, down: true},
				{isKey: true, sym: rfb.XKReturn},
			}
			if got := s.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
				t.Fatalf("terminal shortcut lost Ctrl or left it held: got %+v, want %+v", got, want)
			}
		})
	}
}

func TestWindowsInferredControlReleasesOnFocusLoss(t *testing.T) {
	s, h := keyboardHarness(t)
	s.windowsText = true
	h.router.Queue(key.Event{Name: "C", Modifiers: key.ModCtrl, State: key.Press})
	h.frame()
	h.router.Queue(key.FocusEvent{Focus: false})
	h.frame()
	got := s.input.(*recordedInput).q
	if len(got) != 4 || got[0].sym != rfb.XKControlL || !got[0].down || got[1].sym != 'c' || !got[1].down {
		t.Fatalf("missing terminal interrupt: %+v", got)
	}
	for _, release := range got[2:] {
		if release.down {
			t.Fatalf("focus loss left a shortcut held: %+v", got)
		}
	}
	if len(s.keys.down) != 0 {
		t.Fatal("focus loss retained inferred modifiers")
	}
}
