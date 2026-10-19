//go:build ios

package app

import "github.com/ebitengine/purego/objc"

// hapticPlayer plays an impact on UIKit's main thread. iPhones have a
// Taptic Engine; on iPads UIKit ignores the request.
var hapticPlayer objc.ID

func init() {
	class, err := objc.RegisterClass("MirageHaptics", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: iosInputSel("impact"), Fn: func(_ objc.ID, _ objc.SEL) {
			generator := objc.ID(objc.GetClass("UIImpactFeedbackGenerator")).Send(iosInputSel("alloc"))
			generator = generator.Send(iosInputSel("initWithStyle:"), 1) // UIImpactFeedbackStyleMedium
			if generator == 0 {
				return
			}
			generator.Send(iosInputSel("impactOccurred"))
			generator.Send(iosInputSel("release"))
		}},
	})
	if err != nil {
		panic(err)
	}
	// Retained for the process lifetime.
	hapticPlayer = objc.ID(class).Send(iosInputSel("new"))
}

func haptic() {
	hapticPlayer.Send(iosInputSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosInputSel("impact"), objc.ID(0), false)
}
