//go:build darwin && !ios

package app

import (
	"log"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type inputMethodBindings struct {
	queue     uintptr
	dispatch  func(uintptr, objc.Block)
	roman     objc.ID
	selectors map[string]objc.SEL
	send      func(objc.ID, string, ...any) objc.ID
}

var loadInputMethod = sync.OnceValues(func() (*inputMethodBindings, error) {
	appkit, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	dispatch, err := purego.Dlopen("/usr/lib/system/libdispatch.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	bindings := &inputMethodBindings{selectors: map[string]objc.SEL{}}
	bindings.queue, err = purego.Dlsym(dispatch, "_dispatch_main_q")
	if err != nil {
		return nil, err
	}
	address, err := purego.Dlsym(appkit, "NSAllRomanInputSourcesLocaleIdentifier")
	if err != nil {
		return nil, err
	}
	bindings.roman = **(**objc.ID)(unsafe.Pointer(&address))
	purego.RegisterLibFunc(&bindings.dispatch, dispatch, "dispatch_async")
	for _, name := range []string{"new", "drain", "sharedApplication", "keyWindow", "firstResponder", "respondsToSelector:", "inputContext", "retain", "release", "allowedInputSourceLocales", "selectedKeyboardInputSource", "setAllowedInputSourceLocales:", "setSelectedKeyboardInputSource:", "arrayWithObject:", "discardMarkedText"} {
		bindings.selectors[name] = objc.RegisterName(name)
	}
	bindings.send = func(object objc.ID, name string, args ...any) objc.ID {
		return object.Send(bindings.selectors[name], args...)
	}
	return bindings, nil
})

type inputMethodCapture struct {
	context objc.ID
	client  objc.ID
	locales objc.ID
	source  objc.ID
}

func newKeyboardCapture() *keyboardCapture {
	state := &inputMethodCapture{}
	return &keyboardCapture{update: func(active bool) {
		bindings, err := loadInputMethod()
		if err != nil {
			log.Printf("remote keyboard input: %v", err)
			return
		}
		block := objc.NewBlock(func(_ objc.Block) {
			pool := bindings.send(objc.ID(objc.GetClass("NSAutoreleasePool")), "new")
			defer bindings.send(pool, "drain")
			state.apply(bindings, active)
		})
		bindings.dispatch(bindings.queue, block)
		block.Release()
	}}
}

func (state *inputMethodCapture) apply(bindings *inputMethodBindings, active bool) {
	if !active {
		state.restore(bindings)
		return
	}
	application := bindings.send(objc.ID(objc.GetClass("NSApplication")), "sharedApplication")
	window := bindings.send(application, "keyWindow")
	responder := bindings.send(window, "firstResponder")
	if bindings.send(responder, "respondsToSelector:", bindings.selectors["inputContext"]) == 0 {
		return
	}
	context := bindings.send(responder, "inputContext")
	if context == 0 || context == state.context {
		return
	}
	state.restore(bindings)
	state.context = bindings.send(context, "retain")
	state.client = bindings.send(responder, "retain")
	state.locales = bindings.send(bindings.send(context, "allowedInputSourceLocales"), "retain")
	state.source = bindings.send(bindings.send(context, "selectedKeyboardInputSource"), "retain")
	locales := bindings.send(objc.ID(objc.GetClass("NSArray")), "arrayWithObject:", bindings.roman)
	bindings.send(context, "discardMarkedText")
	bindings.send(context, "setAllowedInputSourceLocales:", locales)
}

func (state *inputMethodCapture) restore(bindings *inputMethodBindings) {
	if state.context == 0 {
		return
	}
	bindings.send(state.context, "discardMarkedText")
	bindings.send(state.context, "setAllowedInputSourceLocales:", state.locales)
	if state.source != 0 {
		bindings.send(state.context, "setSelectedKeyboardInputSource:", state.source)
	}
	bindings.send(state.locales, "release")
	bindings.send(state.source, "release")
	bindings.send(state.context, "release")
	bindings.send(state.client, "release")
	state.context, state.client, state.locales, state.source = 0, 0, 0, 0
}
