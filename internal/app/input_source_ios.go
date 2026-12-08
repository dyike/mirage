//go:build ios

package app

import (
	"fmt"
	"github.com/ebitengine/purego/objc"
	"strings"
	"sync"
)

var inputSourceRequests struct {
	sync.Mutex
	pending []func(error)
}
var inputSourceSwitcher objc.ID

func init() {
	class, err := objc.RegisterClass("MirageInputSourceSwitcher", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: iosInputSel("switchInput"), Fn: func(_ objc.ID, _ objc.SEL) {
			inputSourceRequests.Lock()
			requests := inputSourceRequests.pending
			inputSourceRequests.pending = nil
			inputSourceRequests.Unlock()
			for _, done := range requests {
				done(toggleIOSInputSource())
			}
		}},
	})
	if err != nil {
		panic(err)
	}
	inputSourceSwitcher = objc.ID(class).Send(iosInputSel("new"))
}
func switchInputSource(done func(error)) {
	inputSourceRequests.Lock()
	inputSourceRequests.pending = append(inputSourceRequests.pending, done)
	inputSourceRequests.Unlock()
	inputSourceSwitcher.Send(iosInputSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosInputSel("switchInput"), objc.ID(0), false)
}
func toggleIOSInputSource() error {
	var active *iosInputView
	iosInputViews.Range(func(_, value any) bool {
		v := value.(*iosInputView)
		if objc.Send[bool](v.editor, iosInputSel("isFirstResponder")) {
			active = v
			return false
		}
		return true
	})
	if active == nil {
		return fmt.Errorf("Open the system keyboard before switching input language.")
	}
	current := active.editor.SendSuper(iosInputSel("textInputMode"))
	lang := current.Send(iosInputSel("primaryLanguage"))
	name := ""
	if lang != 0 {
		name = objc.Send[string](lang, iosInputSel("UTF8String"))
	}
	target := "zh"
	if strings.HasPrefix(name, "zh") {
		target = "en"
	}
	if preferredInputMode(target) == 0 {
		return fmt.Errorf("Add Chinese and English keyboards in iOS Settings → General → Keyboard.")
	}
	// Commit a pending candidate before recreating the keyboard session.
	active.editor.Send(iosInputSel("unmarkText"))
	active.commit()
	active.language = target
	active.lastMode = 0
	active.switchingLanguage = true
	active.cancelKeyboardRecovery()
	active.editor.Send(iosInputSel("resignFirstResponder"))
	active.switchingLanguage = false
	active.editor.Send(iosInputSel("becomeFirstResponder"))
	active.editor.Send(iosInputSel("reloadInputViews"))
	return nil
}
