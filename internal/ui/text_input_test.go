package ui

import (
	"fmt"
	"image"
	"reflect"
	"testing"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func TestAndroidInputConnectionEchoesEditsAcrossScaleAndResize(t *testing.T) {
	for _, density := range []float32{1, 1.5, 2.625, 3.5} {
		t.Run(fmt.Sprint(density), func(t *testing.T) {
			s, h := retentionHarness(t, 1)
			s.screen.textInput = &remoteTextInput{}
			h.metric = unit.Metric{PxPerDp: density, PxPerSp: density}
			input := s.screen.input.(*recordedInput)
			input.q = nil
			for i, ch := range "abc" {
				h.size = image.Pt(int(390*density), int(float32(600-i*80)*density))
				s.screen.zoom = 1 + float32(i)*0.5
				h.frame()
				h.router.Queue(
					key.EditEvent{Range: key.Range{Start: i, End: i}, Text: string(ch)},
					key.CompositionEvent{Start: i, End: i + 1},
					key.SelectionEvent{Start: i + 1, End: i + 1},
					key.CompositionEvent{Start: -1, End: -1},
				)
				h.frame()
				state := h.router.EditorState()
				if state.Snippet.Text != "abc"[:i+1] || state.Selection.Range != (key.Range{Start: i + 1, End: i + 1}) {
					t.Fatalf("native state would restart the input connection: %+v", state)
				}
				assertRemoteKeyboardOpen(t, s, h)
			}
			want := []inputEvent{}
			for _, ch := range "abc" {
				want = append(want, inputEvent{isKey: true, sym: uint32(ch), down: true}, inputEvent{isKey: true, sym: uint32(ch)})
			}
			if !reflect.DeepEqual(input.q, want) {
				t.Fatalf("scaled Android input lost or duplicated keys: %+v", input.q)
			}
		})
	}
}

func TestAndroidCompositionCommitReplacementAndDeletion(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.screen.textInput = &remoteTextInput{}
	input := s.screen.input.(*recordedInput)
	input.q = nil
	for _, edit := range []key.EditEvent{
		{Text: "n"},
		{Range: key.Range{End: 1}, Text: "ni"},
		{Range: key.Range{End: 2}, Text: "你"},
	} {
		end := len([]rune(edit.Text))
		h.router.Queue(edit, key.CompositionEvent{End: end}, key.SelectionEvent{Start: end, End: end})
		h.frame()
		if len(input.q) != 0 {
			t.Fatalf("uncommitted composition reached the remote: %+v", input.q)
		}
		if got := h.router.EditorState().Snippet.Text; got != edit.Text {
			t.Fatalf("composition lost native context: %q", got)
		}
	}
	h.router.Queue(key.CompositionEvent{Start: -1, End: -1})
	h.frame()
	if want := []inputEvent{{isKey: true, sym: rfb.RuneKeysym('你'), down: true}, {isKey: true, sym: rfb.RuneKeysym('你')}}; !reflect.DeepEqual(input.q, want) {
		t.Fatalf("candidate was not committed exactly once: %+v", input.q)
	}
	input.q = nil
	// deleteSurroundingText sends an empty EditEvent, not a key event.
	h.router.Queue(key.EditEvent{Range: key.Range{End: 1}}, key.SelectionEvent{})
	h.frame()
	if want := []inputEvent{{isKey: true, sym: rfb.XKBackSpace, down: true}, {isKey: true, sym: rfb.XKBackSpace}}; !reflect.DeepEqual(input.q, want) {
		t.Fatalf("IME backspace did not reach the remote: %+v", input.q)
	}
	if state := h.router.EditorState(); state.Snippet.Text != "" || state.Selection.Range != (key.Range{}) {
		t.Fatalf("deleted text remained in native state: %+v", state)
	}
}

func TestAndroidCompositionSurvivesChromeAndCancelsWithoutTyping(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.screen.textInput = &remoteTextInput{}
	input := s.screen.input.(*recordedInput)
	input.q = nil
	h.router.Queue(key.EditEvent{Text: "ni"}, key.CompositionEvent{End: 2}, key.SelectionEvent{Start: 2, End: 2})
	h.frame()
	for _, action := range []string{"Show toolbar", "Show connection information", "Back to controls", "Hide toolbar", "Show toolbar"} {
		tapToolbarControl(t, h, action)
		assertRemoteKeyboardOpen(t, s, h)
		if h.router.EditorState().Snippet.Text != "ni" {
			t.Fatal("chrome interaction reset native composition")
		}
	}
	h.router.Queue(key.EditEvent{Range: key.Range{End: 2}}, key.SelectionEvent{}, key.CompositionEvent{Start: -1, End: -1})
	h.frame()
	if len(input.q) != 0 {
		t.Fatalf("canceled composition sent keys: %+v", input.q)
	}
}

func TestAndroidCorrectionAndEmojiUseRuneRanges(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.screen.textInput = &remoteTextInput{}
	input := s.screen.input.(*recordedInput)
	h.router.Queue(key.EditEvent{Text: "cat"}, key.SelectionEvent{Start: 3, End: 3})
	h.frame()
	input.q = nil
	h.router.Queue(key.EditEvent{Range: key.Range{End: 3}, Text: "car😀"}, key.SelectionEvent{Start: 4, End: 4})
	h.frame()
	want := []inputEvent{
		{isKey: true, sym: rfb.XKBackSpace, down: true}, {isKey: true, sym: rfb.XKBackSpace},
		{isKey: true, sym: 'r', down: true}, {isKey: true, sym: 'r'},
		{isKey: true, sym: rfb.RuneKeysym('😀'), down: true}, {isKey: true, sym: rfb.RuneKeysym('😀')},
	}
	if !reflect.DeepEqual(input.q, want) {
		t.Fatalf("correction resent unchanged text or split an emoji: %+v", input.q)
	}
	if state := h.router.EditorState(); state.Snippet.Text != "car😀" || state.Snippet.End != 4 || state.Selection.End != 4 {
		t.Fatalf("native indexes are not in runes: %+v", state)
	}
}

func TestAndroidEditBeforeReturnInSameFrame(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.screen.textInput = &remoteTextInput{}
	input := s.screen.input.(*recordedInput)
	input.q = nil
	h.router.Queue(
		key.EditEvent{Text: "a"},
		key.SelectionEvent{Start: 1, End: 1},
		key.Event{Name: key.NameReturn, State: key.Press},
		key.Event{Name: key.NameReturn, State: key.Release},
	)
	h.frame()
	want := []inputEvent{
		{isKey: true, sym: 'a', down: true}, {isKey: true, sym: 'a'},
		{isKey: true, sym: rfb.XKReturn, down: true}, {isKey: true, sym: rfb.XKReturn},
	}
	if !reflect.DeepEqual(input.q, want) {
		t.Fatalf("fast submit lost or reordered the last edit: %+v", input.q)
	}
}

func TestMobileDeleteTapThenTyping(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.screen.textEvents = true
	s.screen.textInput = nil // iOS commits text, without Android's local document.
	input := s.screen.input.(*recordedInput)
	input.q = nil
	h.router.Queue(key.EditEvent{Text: "a"})
	h.frame()
	for range 3 {
		h.router.Queue(key.Event{Name: key.NameDeleteBackward, State: key.Press}, key.Event{Name: key.NameDeleteBackward, State: key.Release})
		h.frame()
	}
	h.router.Queue(key.EditEvent{Text: "b中"})
	h.frame()
	var want []inputEvent
	for _, sym := range []uint32{'a', rfb.XKBackSpace, rfb.XKBackSpace, rfb.XKBackSpace, 'b', rfb.RuneKeysym('中')} {
		want = append(want, inputEvent{isKey: true, sym: sym, down: true}, inputEvent{isKey: true, sym: sym})
	}
	if !reflect.DeepEqual(input.q, want) {
		t.Fatalf("delete/retype sequence: got %+v, want %+v", input.q, want)
	}
	if len(s.screen.keys.down) != 0 {
		t.Fatalf("keys remain held: %v", s.screen.keys.down)
	}
	assertRemoteKeyboardOpen(t, s, h)
}
