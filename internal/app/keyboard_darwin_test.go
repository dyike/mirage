//go:build darwin && !ios

package app

import (
	"reflect"
	"testing"

	"github.com/ebitengine/purego/objc"
)

func TestInputMethodBindings(t *testing.T) {
	bindings, err := loadInputMethod()
	if err != nil {
		t.Fatal(err)
	}
	if bindings.queue == 0 || bindings.roman == 0 || bindings.dispatch == nil || bindings.selectors["inputContext"] == 0 {
		t.Fatal("incomplete AppKit input method bindings")
	}
}

func TestInputMethodCaptureRestoresContext(t *testing.T) {
	const context, client, originalLocales, originalSource, romanLocales objc.ID = 10, 20, 30, 40, 50
	var calls []string
	var policies, sources []objc.ID
	var released []objc.ID
	bindings := &inputMethodBindings{roman: 60, selectors: map[string]objc.SEL{}}
	bindings.send = func(object objc.ID, name string, args ...any) objc.ID {
		calls = append(calls, name)
		switch name {
		case "sharedApplication", "keyWindow", "respondsToSelector:":
			return 1
		case "firstResponder":
			return client
		case "inputContext":
			return context
		case "retain":
			return object
		case "allowedInputSourceLocales":
			return originalLocales
		case "selectedKeyboardInputSource":
			return originalSource
		case "arrayWithObject:":
			if args[0] != bindings.roman {
				t.Fatal("capture did not use the Roman input source locale")
			}
			return romanLocales
		case "setAllowedInputSourceLocales:":
			policies = append(policies, args[0].(objc.ID))
		case "setSelectedKeyboardInputSource:":
			sources = append(sources, args[0].(objc.ID))
		case "release":
			released = append(released, object)
		}
		return 0
	}
	state := &inputMethodCapture{}
	state.apply(bindings, true)
	state.apply(bindings, true)
	if !reflect.DeepEqual(policies, []objc.ID{romanLocales}) {
		t.Fatalf("capture reapplied the input source policy: %v", policies)
	}
	state.apply(bindings, false)
	if !reflect.DeepEqual(policies, []objc.ID{romanLocales, originalLocales}) || !reflect.DeepEqual(sources, []objc.ID{originalSource}) {
		t.Fatalf("local input method was not restored: policies=%v sources=%v", policies, sources)
	}
	if !reflect.DeepEqual(released, []objc.ID{originalLocales, originalSource, context, client}) {
		t.Fatalf("native context references were not released: %v", released)
	}
	if *state != (inputMethodCapture{}) {
		t.Fatalf("native context was retained after restoration: %+v", state)
	}
	count := len(calls)
	state.apply(bindings, false)
	if len(calls) != count {
		t.Fatal("restoring an inactive context touched the input method")
	}
}
