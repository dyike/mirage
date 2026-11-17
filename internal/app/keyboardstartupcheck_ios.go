//go:build ios && keyboardstartupcheck

package app

import (
	"os"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/mirage/internal/inputtrace"
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Unlike keyboardcheck, this fixture sends pointer events through the actual
// window router. It never calls the native keyboard-show entry point.
// Launch with -host 127.0.0.1:5998 -proto vnc -connect against a test server.
func init() {
	if os.Getenv("MIRAGE_STARTUP_WINDOW_DELAY") == "1" {
		// Force the same ordering as a slow cold launch: scene activation
		// completes before the deferred view is attached and observes it.
		class := objc.GetClass("KeelSceneDelegate")
		var replace func(objc.Class, objc.SEL, objc.IMP, string) objc.IMP
		purego.RegisterLibFunc(&replace, purego.RTLD_DEFAULT, "class_replaceMethod")
		var original func(objc.ID, objc.SEL)
		if class == 0 {
			panic("startup check: KeelSceneDelegate is unavailable")
		}
		if !class.AddMethod(iosInputSel("startupDelayedShow"), objc.NewIMP(func(self objc.ID, _ objc.SEL) {
			original(self, iosInputSel("showWindow"))
		}), "v@:") {
			panic("startup check: cannot install delayed window callback")
		}
		previous := replace(class, iosInputSel("showWindow"), objc.NewIMP(func(self objc.ID, _ objc.SEL) {
			self.Send(iosInputSel("performSelector:withObject:afterDelay:"), iosInputSel("startupDelayedShow"), objc.ID(0), float64(.75))
		}), "v@:")
		if previous == 0 {
			panic("startup check: showWindow is unavailable")
		}
		purego.RegisterFunc(&original, uintptr(previous))
	}
	ticks := 0
	var view objc.ID
	var find func(objc.ID) objc.ID
	find = func(v objc.ID) objc.ID {
		if v.Send(iosInputSel("isKindOfClass:"), objc.GetClass("GioView")) != 0 {
			return v
		}
		children := v.Send(iosInputSel("subviews"))
		for i, n := uintptr(0), uintptr(children.Send(iosInputSel("count"))); i < n; i++ {
			if found := find(children.Send(iosInputSel("objectAtIndex:"), i)); found != 0 {
				return found
			}
		}
		return 0
	}
	class, err := objc.RegisterClass("MirageKeyboardStartupCheck", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: iosInputSel("tick"), Fn: func(self objc.ID, _ objc.SEL) {
			ticks++
			app := objc.ID(objc.GetClass("UIApplication")).Send(iosInputSel("sharedApplication"))
			windows := app.Send(iosInputSel("windows"))
			for i, n := uintptr(0), uintptr(windows.Send(iosInputSel("count"))); i < n; i++ {
				w := windows.Send(iosInputSel("objectAtIndex:"), i)
				if w.Send(iosInputSel("isKeyWindow")) != 0 {
					view = find(w.Send(iosInputSel("rootViewController")).Send(iosInputSel("view")))
					inputtrace.Keyboard("startup heartbeat tick=%d main=%v appState=%d sceneState=%d view=%x", ticks, objc.ID(objc.GetClass("NSThread")).Send(iosInputSel("isMainThread")) != 0, app.Send(iosInputSel("applicationState")), w.Send(iosInputSel("windowScene")).Send(iosInputSel("activationState")), uintptr(view))
				}
			}
			if ticks == 6 && view != 0 {
				bounds := objc.Send[iosInputRect](view, iosInputSel("bounds"))
				scale := objc.Send[float64](view, iosInputSel("contentScaleFactor"))
				// The app's button sits just above the bottom safe-area inset.
				at := f32.Pt(float32((bounds.W-22)*scale), float32((bounds.H-42)*scale))
				inputtrace.Keyboard("startup tap position=%v bounds=%v scale=%v", at, bounds, scale)
				for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
					iosInjectEvent(view, pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 7, Position: at, Time: time.Duration(ticks) * time.Second})
				}
			}
			if ticks < 20 {
				self.Send(iosInputSel("performSelector:withObject:afterDelay:"), iosInputSel("tick"), objc.ID(0), float64(.5))
			}
		}},
	})
	if err != nil {
		panic(err)
	}
	objc.ID(class).Send(iosInputSel("new")).Send(iosInputSel("performSelector:withObject:afterDelay:"), iosInputSel("tick"), objc.ID(0), float64(.5))
}
