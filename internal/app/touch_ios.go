//go:build ios

package app

import (
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type iosTouchEnd func(objc.ID, objc.SEL, objc.ID, objc.ID)

// Keel v0.3.5 clears its entire UITouch -> pointer.ID map at the end of
// every touchesEnded: batch, including when another finger is still down.
// Preserve the map until the last contact belonging to this view has ended.
// The moved entry point uses the same native forwarding loop without clearing
// the map; UITouch.phase still delivers Release/Cancel, not a synthetic Move.
func iosForwardTouchEnd(view objc.ID, cmd objc.SEL, touches, event objc.ID, end iosTouchEnd) {
	all := event.Send(iosInputSel("allTouches")).Send(iosInputSel("allObjects"))
	for i, count := uintptr(0), uintptr(all.Send(iosInputSel("count"))); i < count; i++ {
		touch := all.Send(iosInputSel("objectAtIndex:"), i)
		phase := uintptr(touch.Send(iosInputSel("phase")))
		// UITouchPhaseBegan, Moved and Stationary are the active phases.
		if phase <= 2 && touch.Send(iosInputSel("view")) == view {
			view.Send(iosInputSel("touchesMoved:withEvent:"), touches, event)
			return
		}
	}
	end(view, cmd, touches, event)
}

func init() {
	gio := objc.GetClass("GioView")
	if gio == 0 {
		panic("mirage: Keel iOS touch view is unavailable")
	}
	var replace func(objc.Class, objc.SEL, objc.IMP, string) objc.IMP
	purego.RegisterLibFunc(&replace, purego.RTLD_DEFAULT, "class_replaceMethod")
	for _, name := range []string{"touchesEnded:withEvent:", "touchesCancelled:withEvent:"} {
		var original iosTouchEnd
		imp := objc.NewIMP(func(view objc.ID, cmd objc.SEL, touches, event objc.ID) {
			iosForwardTouchEnd(view, cmd, touches, event, original)
		})
		previous := replace(gio, iosInputSel(name), imp, "v@:@@")
		if previous == 0 {
			panic("mirage: incompatible Keel iOS touch method: " + name)
		}
		purego.RegisterFunc(&original, uintptr(previous))
	}
}
