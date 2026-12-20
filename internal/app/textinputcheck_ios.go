//go:build ios && imecheck

package app

import (
	"fmt"
	"runtime/cgo"
	"strings"

	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/key"

	"github.com/ebitengine/purego/objc"
)

// Build with GOFLAGS=-tags=imecheck to exercise UIKit's real marked-text
// methods on the device's main thread before launching the normal interface.
// This fixture uses a separate receiver, never a user's field or credentials.
type inputCheckEvents struct{ events []key.Event }

func (s *inputCheckEvents) ProcessEvent(e event.Event) {
	if k, ok := e.(key.Event); ok {
		s.events = append(s.events, k)
	}
}

func init() {
	events := &inputCheckEvents{}
	handle := cgo.NewHandle(events)
	defer handle.Delete()
	var received strings.Builder
	var compText string
	var compCaret int
	var composing bool
	setNativeCompositionHandler(func(text string, caret int, active bool) {
		compText, compCaret, composing = text, caret, active
	})
	defer setNativeCompositionHandler(nil)
	deletes := 0
	sink, err := objc.RegisterClass("MirageInputCheck", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: iosInputSel("handle"), Fn: func(_ objc.ID, _ objc.SEL) uintptr { return uintptr(handle) }},
		{Cmd: iosInputSel("insertText:"), Fn: func(_ objc.ID, _ objc.SEL, text objc.ID) {
			received.WriteString(objc.Send[string](text, iosInputSel("UTF8String")))
		}},
		{Cmd: iosInputSel("deleteBackward"), Fn: func(_ objc.ID, _ objc.SEL) { deletes++ }},
	})
	if err != nil {
		panic(err)
	}
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(iosInputSel("new"))
	defer pool.Send(iosInputSel("drain"))
	owner := objc.ID(sink).Send(iosInputSel("new"))
	defer owner.Send(iosInputSel("release"))
	editor := objc.ID(objc.GetClass("MirageTextInput")).Send(iosInputSel("new"))
	defer editor.Send(iosInputSel("release"))
	v := &iosInputView{owner: owner, editor: editor}
	iosInputViews.Store(editor, v)
	editor.Send(iosInputSel("setDelegate:"), editor)
	v.reset()
	type nsRange struct{ Location, Length uintptr }
	marked := iosInputSel("setMarkedText:selectedRange:")
	check := func(ok bool, message string) {
		if !ok {
			panic("MIRAGE_IME_CHECK: " + message)
		}
	}
	editor.Send(marked, iosInputString("ni"), nsRange{Location: 2})
	v.commit()
	check(composing && compText == "ni" && compCaret == 2, "marked Pinyin preedit was not reported")
	remoteSoftwareKeyboard.active.Store(true)
	defer remoteSoftwareKeyboard.active.Store(false)
	if english := preferredEnglishInputMode(); english != 0 {
		mode := editor.Send(iosInputSel("textInputMode"))
		check(mode == english, "remote keyboard did not prefer installed English input mode")
	}
	if chinese := preferredInputMode("zh"); chinese != 0 {
		v.language = "zh"
		check(editor.Send(iosInputSel("textInputMode")) == chinese, "explicit Chinese input source was ignored")
		v.language = "en"
		if english := preferredEnglishInputMode(); english != 0 {
			check(editor.Send(iosInputSel("textInputMode")) == english, "switching back to English failed")
		}
	}
	check(editor.Send(iosInputSel("keyboardType")) == 0, "keyboard type blocks switching to Chinese")
	for range 5 {
		check(v.preserveOnShow(true), "remote focus refresh reset composition")
		check(editor.Send(iosInputSel("markedTextRange")) != 0, "remote focus refresh lost marked Pinyin")
	}
	v.commit()
	check(received.Len() == 0, "unconfirmed Pinyin escaped the native editor")
	editor.Send(marked, iosInputString("你"), nsRange{Location: 1})
	editor.Send(iosInputSel("unmarkText"))
	check(received.String() == "你", "Chinese candidate did not commit")
	check(!composing && compText == "", "committed candidate left preedit active")
	v.commit()
	check(received.String() == "你", "candidate committed twice")
	editor.Send(iosInputSel("insertText:"), iosInputString("abc123🙂"))
	check(received.String() == "你abc123🙂", "Latin text or emoji changed")
	check(objc.Send[string](editor.Send(iosInputSel("text")), iosInputSel("UTF8String")) == iosInputSentinel, "committed typing accumulated in the native editor")
	v.commit()
	check(received.String() == "你abc123🙂", "direct typing was committed twice")
	editor.Send(iosInputSel("deleteBackward"))
	check(len(events.events) == 2 && events.events[0] == (key.Event{Name: key.NameDeleteBackward, State: key.Press}) && events.events[1] == (key.Event{Name: key.NameDeleteBackward, State: key.Release}), "software backspace did not send a complete tap")
	// iPadOS requested a seven-unit replacement range when repeat accelerated.
	// Reaching the document start here suppresses subsequent delete callbacks.
	caret := editor.Send(iosInputSel("selectedTextRange")).Send(iosInputSel("end"))
	before := editor.Send(iosInputSel("offsetFromPosition:toPosition:"), editor.Send(iosInputSel("beginningOfDocument")), caret)
	check(int(before) > 7, "accelerated backspace would reach the beginning of the hidden editor")
	const repeats = 40
	for range repeats {
		editor.Send(iosInputSel("deleteBackward"))
	}
	check(len(events.events) == 2*(1+repeats), "sustained backspace lost key events")
	check(objc.Send[string](editor.Send(iosInputSel("text")), iosInputSel("UTF8String")) == iosInputSentinel, "backspace consumed the native prefix")
	v.commit()
	check(received.String() == "你abc123🙂", "native prefix leaked after repeated deletion")
	events.events = nil
	editor.Send(iosInputSel("insertText:"), iosInputString("x"))
	check(received.String() == "你abc123🙂x", "typing stopped after backspace")
	editor.Send(marked, iosInputString("hao"), nsRange{Location: 3})
	v.commit()
	check(composing && compText == "hao" && compCaret == 3, "updated Pinyin preedit was not reported")
	editor.Send(iosInputSel("deleteBackward"))
	check(deletes == 0 && len(events.events) == 0, "composition backspace deleted committed text")
	editor.Send(marked, iosInputString("ha"), nsRange{Location: 2})
	v.commit()
	check(composing && compText == "ha" && compCaret == 2, "shortened Pinyin preedit was not reported")
	v.reset()
	check(!composing && compText == "", "reset did not clear preedit")
	check(received.String() == "你abc123🙂x", "cancelled composition was committed")
	remoteSoftwareKeyboard.active.Store(false)
	capture := newKeyboardCapture()
	capture.setActive(true)
	editor.Send(marked, iosInputString("hao"), nsRange{Location: 3})
	for range 5 {
		check(v.preserveOnShow(true), "hardware mouse refocus reset composition with key dock hidden")
		check(editor.Send(iosInputSel("markedTextRange")) != 0, "hardware mouse refocus lost marked Pinyin")
	}
	editor.Send(marked, iosInputString("好"), nsRange{Location: 1})
	editor.Send(iosInputSel("unmarkText"))
	check(received.String() == "你abc123🙂x好", "hardware candidate did not commit once with key dock hidden")
	capture.setActive(false)
	editor.Send(marked, iosInputString("library"), nsRange{Location: 7})
	check(!v.preserveOnShow(true), "library field change incorrectly kept a remote composition")
	check(editor.Send(iosInputSel("markedTextRange")) == 0, "library field change did not reset composition")
	fmt.Println("MIRAGE_IME_CHECK: PASS (English preferred with default keyboard type, Pinyin survives software/hardware remote refocus, Chinese commit with key dock hidden, no duplicate, Latin, emoji, backspace, cancellation, library isolation)")
}
