package ui

import (
	"slices"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// Android edits a local document, even for a remote desktop. Echo its snippet
// and selection back to Gio: leaving them empty restarts the InputConnection
// after every key and drops subsequent edits on the now-inactive connection.
// Keep preedit locally until the IME commits it. sent tracks only text already
// forwarded to the remote computer, so replacements and backspace work too.
type remoteTextInput struct {
	text, sent                []rune
	selection                 key.Range
	composing                 bool
	caret                     int
	deleteBefore, deleteAfter int
	dirty, snippetDirty       bool
	snippet                   string
}

func (t *remoteTextInput) edit(ev key.EditEvent) {
	t.dirty, t.snippetDirty = true, true
	start, end := min(ev.Range.Start, ev.Range.End), max(ev.Range.Start, ev.Range.End)
	// The remote document extends beyond our local snippet. A deletion at
	// its boundary must still reach the remote application.
	if ev.Text == "" {
		t.deleteBefore += max(0, min(end, 0)-start)
		t.deleteAfter += max(0, end-max(start, len(t.text)))
	}
	start, end = max(0, min(start, len(t.text))), max(0, min(end, len(t.text)))
	replacement := []rune(ev.Text)
	t.text = slices.Replace(t.text, start, end, replacement...)
	pos := start + len(replacement)
	t.selection = key.Range{Start: pos, End: pos}
}

func (t *remoteTextInput) move(s *screen, to int) {
	for t.caret > to {
		s.input.Key(rfb.XKLeft, true)
		s.input.Key(rfb.XKLeft, false)
		t.caret--
	}
	for t.caret < to {
		s.input.Key(rfb.XKRight, true)
		s.input.Key(rfb.XKRight, false)
		t.caret++
	}
}

func (t *remoteTextInput) flush(s *screen) {
	if t.composing {
		return
	}
	to := max(0, min(t.selection.End, len(t.text)))
	if !t.dirty && t.caret == to {
		return // Video frames must not repeatedly diff the IME document.
	}
	t.dirty = false
	prefix := 0
	for prefix < min(len(t.sent), len(t.text)) && t.sent[prefix] == t.text[prefix] {
		prefix++
	}
	oldEnd, newEnd := len(t.sent), len(t.text)
	for oldEnd > prefix && newEnd > prefix && t.sent[oldEnd-1] == t.text[newEnd-1] {
		oldEnd--
		newEnd--
	}
	if oldEnd > prefix || newEnd > prefix {
		t.move(s, oldEnd)
		for range oldEnd - prefix {
			s.tap(rfb.XKBackSpace)
		}
		if newEnd > prefix {
			s.typeText(string(t.text[prefix:newEnd]))
		}
		t.caret = newEnd
		t.sent = slices.Clone(t.text)
	}
	for range t.deleteBefore {
		s.tap(rfb.XKBackSpace)
	}
	for range t.deleteAfter {
		s.tap(rfb.XKDelete)
	}
	t.deleteBefore, t.deleteAfter = 0, 0
	t.move(s, to)
	// This is input-method context, not a copy of the remote document.
	if len(t.text) > 4096 {
		*t = remoteTextInput{}
	}
}

func (s *screen) resetTextInput() {
	if s.textInput != nil && !s.textInput.composing {
		// A native edit and Return/navigation can arrive in the same frame.
		// Send the edit first, before discarding its input-method context.
		s.textInput.flush(s)
		*s.textInput = remoteTextInput{}
	}
}

func (t *remoteTextInput) sync(gtx core.C, s *screen) {
	key.InputHintOp{Tag: s, Hint: key.HintAny}.Add(gtx.Ops)
	if !gtx.Source.Focused(s) {
		return
	}
	if t.snippetDirty {
		t.snippet, t.snippetDirty = string(t.text), false
	}
	gtx.Execute(key.SnippetCmd{Tag: s, Snippet: key.Snippet{Range: key.Range{End: len(t.text)}, Text: t.snippet}})
	gtx.Execute(key.SelectionCmd{Tag: s, Range: t.selection})
}
