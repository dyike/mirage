//go:build ios && keyboardcheck

package app

import (
	"fmt"
	"os"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Build with GOFLAGS=-tags=keyboardcheck and open the remote keyboard normally.
// The first native focus attempt fails deliberately. A keyboardDidShow event
// after another attempt proves that the real UIKit presentation recovered.
// MIRAGE_KEYBOARD_AUTOCHECK=1 also invokes that entry point automatically in
// the attached key window and fails if UIKit never reports a presentation.
// This fixture never reads or logs text, credentials or a user's input.
func init() {
	var attempts int
	var injected bool
	var verified bool
	var owner objc.ID
	checker, err := objc.RegisterClass("MirageKeyboardPresentationCheck", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: iosInputSel("install"), Fn: func(self objc.ID, _ objc.SEL) {
			if _, err := purego.Dlopen("/System/Library/Frameworks/GameController.framework/GameController", purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil {
				keyboard := objc.ID(objc.GetClass("GCKeyboard")).Send(iosInputSel("coalescedKeyboard"))
				fmt.Printf("MIRAGE_KEYBOARD_CHECK: hardware keyboard connected=%v\n", keyboard != 0)
			}
			class := objc.GetClass("MirageTextInput")
			if class == 0 || !class.AddMethod(iosInputSel("becomeFirstResponder"), objc.NewIMP(func(editor objc.ID, cmd objc.SEL) bool {
				if remoteSoftwareKeyboard.active.Load() {
					attempts++
					if !injected {
						injected = true
						fmt.Println("MIRAGE_KEYBOARD_CHECK: injected initial focus failure")
						return false
					}
				}
				accepted := byte(editor.SendSuper(cmd)) != 0
				if remoteSoftwareKeyboard.active.Load() {
					app := objc.ID(objc.GetClass("UIApplication")).Send(iosInputSel("sharedApplication"))
					fmt.Printf("MIRAGE_KEYBOARD_CHECK: focus attempt=%d accepted=%v appState=%d\n", attempts, accepted, uintptr(app.Send(iosInputSel("applicationState"))))
				}
				return accepted
			}), "B@:") {
				panic("MIRAGE_KEYBOARD_CHECK: could not install initial focus failure")
			}
			objc.ID(objc.GetClass("NSNotificationCenter")).Send(iosInputSel("defaultCenter")).
				Send(iosInputSel("addObserver:selector:name:object:"), self, iosInputSel("shown:"), iosInputString("UIKeyboardDidShowNotification"), objc.ID(0))
			fmt.Println("MIRAGE_KEYBOARD_CHECK: ready; open a remote keyboard")
			if os.Getenv("MIRAGE_KEYBOARD_AUTOCHECK") == "1" {
				self.Send(iosInputSel("performSelector:withObject:afterDelay:"), iosInputSel("checkPresentation"), objc.ID(0), float64(.5))
			}
		}},
		{Cmd: iosInputSel("checkPresentation"), Fn: func(self objc.ID, _ objc.SEL) {
			// Native component integration test: exercise the same responder
			// entry point as Gio, without synthesizing device input events.
			app := objc.ID(objc.GetClass("UIApplication")).Send(iosInputSel("sharedApplication"))
			scenes := app.Send(iosInputSel("connectedScenes")).Send(iosInputSel("allObjects"))
			for i, n := uintptr(0), uintptr(scenes.Send(iosInputSel("count"))); i < n; i++ {
				scene := scenes.Send(iosInputSel("objectAtIndex:"), i)
				if scene.Send(iosInputSel("respondsToSelector:"), iosInputSel("windows")) == 0 {
					continue
				}
				windows := scene.Send(iosInputSel("windows"))
				for j, count := uintptr(0), uintptr(windows.Send(iosInputSel("count"))); j < count; j++ {
					window := windows.Send(iosInputSel("objectAtIndex:"), j)
					if window.Send(iosInputSel("isKeyWindow")) != 0 {
						owner = keyboardCheckGioView(window.Send(iosInputSel("rootViewController")).Send(iosInputSel("view")))
					}
				}
			}
			if owner == 0 {
				panic("MIRAGE_KEYBOARD_CHECK: no attached key-window input view")
			}
			remoteSoftwareKeyboard.active.Store(true)
			owner.Send(iosInputSel("becomeFirstResponder"))
			self.Send(iosInputSel("performSelector:withObject:afterDelay:"), iosInputSel("checkResult"), objc.ID(0), float64(2))
		}},
		{Cmd: iosInputSel("checkResult"), Fn: func(self objc.ID, _ objc.SEL) {
			if !verified {
				panic(fmt.Sprintf("MIRAGE_KEYBOARD_CHECK: keyboard did not appear, attempts=%d active=%v", attempts, remoteSoftwareKeyboard.active.Load()))
			}
			owner.Send(iosInputSel("resignFirstResponder"))
			remoteSoftwareKeyboard.active.Store(false)
			self.Send(iosInputSel("performSelector:withObject:afterDelay:"), iosInputSel("checkCancellation"), objc.ID(0), float64(.8))
		}},
		{Cmd: iosInputSel("checkCancellation"), Fn: func(_ objc.ID, _ objc.SEL) {
			iosInputViews.Range(func(_, value any) bool {
				v := value.(*iosInputView)
				if v.owner == owner && (v.wantsKeyboard || v.presentation.pending || v.restoring || byte(v.editor.Send(iosInputSel("isFirstResponder"))) != 0) {
					panic("MIRAGE_KEYBOARD_CHECK: explicit hide reopened the editor through its parent")
				}
				return true
			})
			fmt.Println("MIRAGE_KEYBOARD_CHECK: PASS (automatic native presentation and explicit cancellation)")
		}},
		{Cmd: iosInputSel("shown:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			remoteShown := false
			iosInputViews.Range(func(_, value any) bool {
				v := value.(*iosInputView)
				if v.owner.Send(iosInputSel("isKindOfClass:"), objc.GetClass("GioView")) != 0 && byte(v.editor.Send(iosInputSel("isFirstResponder"))) != 0 {
					if byte(v.owner.Send(iosInputSel("isFirstResponder"))) != 0 {
						panic("MIRAGE_KEYBOARD_CHECK: parent and editor both claim first responder")
					}
					remoteShown = remoteSoftwareKeyboard.active.Load()
				}
				return true
			})
			if injected && attempts >= 2 && remoteShown {
				verified = true
				fmt.Printf("MIRAGE_KEYBOARD_CHECK: PASS (UIKit keyboard shown after injected failure, focus attempts=%d)\n", attempts)
			}
		}},
	})
	if err != nil {
		panic(err)
	}
	target := objc.ID(checker).Send(iosInputSel("new"))
	// UIKit's main run loop starts after all package initializers, including
	// the real text input bridge, have completed.
	target.Send(iosInputSel("performSelector:withObject:afterDelay:"), iosInputSel("install"), objc.ID(0), float64(1))
}

func keyboardCheckGioView(view objc.ID) objc.ID {
	if view.Send(iosInputSel("isKindOfClass:"), objc.GetClass("GioView")) != 0 {
		return view
	}
	children := view.Send(iosInputSel("subviews"))
	for i, count := uintptr(0), uintptr(children.Send(iosInputSel("count"))); i < count; i++ {
		if found := keyboardCheckGioView(children.Send(iosInputSel("objectAtIndex:"), i)); found != 0 {
			return found
		}
	}
	return 0
}
