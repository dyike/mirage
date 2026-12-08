//go:build ios

package app

import (
	"sync/atomic"

	"github.com/ebitengine/purego/objc"
)

var darkStatusBar atomic.Bool
var appearanceUpdater objc.ID

func init() {
	controller := objc.GetClass("GioViewController")
	if controller == 0 || !controller.AddMethod(iosInputSel("preferredStatusBarStyle"), objc.NewIMP(func(_ objc.ID, _ objc.SEL) uintptr {
		if darkStatusBar.Load() {
			return 1 // UIStatusBarStyleLightContent
		}
		return 0 // UIStatusBarStyleDefault
	}), "q@:") {
		panic("mirage: incompatible Keel iOS status bar controller")
	}
	updater, err := objc.RegisterClass("MirageAppearanceUpdater", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: iosInputSel("updateStatusBar"), Fn: func(_ objc.ID, _ objc.SEL) {
			// UIKit work is dispatched onto its main thread, not the Go UI
			// layout goroutine. Update only this application's scene windows.
			app := objc.ID(objc.GetClass("UIApplication")).Send(iosInputSel("sharedApplication"))
			scenes := app.Send(iosInputSel("connectedScenes")).Send(iosInputSel("allObjects"))
			for i, count := uintptr(0), uintptr(scenes.Send(iosInputSel("count"))); i < count; i++ {
				scene := scenes.Send(iosInputSel("objectAtIndex:"), i)
				if byte(scene.Send(iosInputSel("respondsToSelector:"), iosInputSel("windows"))) == 0 {
					continue
				}
				windows := scene.Send(iosInputSel("windows"))
				for j, n := uintptr(0), uintptr(windows.Send(iosInputSel("count"))); j < n; j++ {
					window := windows.Send(iosInputSel("objectAtIndex:"), j)
					if byte(window.Send(iosInputSel("respondsToSelector:"), iosInputSel("setOverrideUserInterfaceStyle:"))) != 0 {
						style := uintptr(1) // UIUserInterfaceStyleLight
						if darkStatusBar.Load() {
							style = 2 // UIUserInterfaceStyleDark
						}
						window.Send(iosInputSel("setOverrideUserInterfaceStyle:"), style)
					}
					window.Send(iosInputSel("rootViewController")).Send(iosInputSel("setNeedsStatusBarAppearanceUpdate"))
				}
			}
		}},
	})
	if err != nil {
		panic(err)
	}
	// Retain the dispatcher for the process lifetime; UIKit calls it later.
	appearanceUpdater = objc.ID(updater).Send(iosInputSel("new"))
}

func setAppearance(dark bool) {
	darkStatusBar.Store(dark)
	appearanceUpdater.Send(iosInputSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosInputSel("updateStatusBar"), objc.ID(0), false)
}
