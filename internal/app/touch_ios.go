//go:build ios

package app

import (
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type iosTouchEnd func(objc.ID, objc.SEL, objc.ID, objc.ID)

// Keel v0.3.6 clears its entire UITouch -> pointer.ID map at the end of
// every touchesEnded: batch, including when another finger is still down.
// Preserve the map until the last contact belonging to this view has ended.
// The moved entry point uses the same native forwarding loop without clearing
// the map; UITouch.phase still delivers Release/Cancel, not a synthetic Move.
func iosForwardTouchEnd(view objc.ID, cmd objc.SEL, touches, event objc.ID, end iosTouchEnd) {
	all := event.Send(iosInputSel("allTouches")).Send(iosInputSel("allObjects"))
	for i, count := uintptr(0), uintptr(all.Send(iosInputSel("count"))); i < count; i++ {
		touch := all.Send(iosInputSel("objectAtIndex:"), i)
		if uintptr(touch.Send(iosInputSel("type"))) == 3 { // UITouchTypeIndirectPointer
			continue
		}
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
	// iPadOS turns three-finger swipes and pinches into Undo, Redo, Copy
	// and Paste and cancels the touches. On the remote desktop three
	// fingers drag, so opt out of the system's editing gestures.
	controller := objc.GetClass("GioViewController")
	if controller == 0 || !controller.AddMethod(iosInputSel("editingInteractionConfiguration"), objc.NewIMP(func(_ objc.ID, _ objc.SEL) uintptr {
		return 0 // UIEditingInteractionConfigurationNone
	}), "q@:") {
		panic("mirage: incompatible Keel iOS view controller")
	}

	gio := objc.GetClass("GioView")
	if gio == 0 {
		panic("mirage: Keel iOS touch view is unavailable")
	}
	var replace func(objc.Class, objc.SEL, objc.IMP, string) objc.IMP
	purego.RegisterLibFunc(&replace, purego.RTLD_DEFAULT, "class_replaceMethod")
	for _, name := range []string{"touchesBegan:withEvent:", "touchesMoved:withEvent:", "touchesEnded:withEvent:", "touchesCancelled:withEvent:"} {
		var original iosTouchEnd
		imp := objc.NewIMP(func(view objc.ID, cmd objc.SEL, touches, event objc.ID) {
			// iPadOS reports mouse and trackpad buttons as indirect-pointer
			// touches. Convert them to mouse events before Keel's original
			// handler labels every UITouch as a finger.
			if direct, split := iosForwardIndirectPointers(view, touches, event); split {
				touches = direct
				if touches.Send(iosInputSel("count")) == 0 {
					return
				}
			}
			if name == "touchesEnded:withEvent:" || name == "touchesCancelled:withEvent:" {
				iosForwardTouchEnd(view, cmd, touches, event, original)
				return
			}
			original(view, cmd, touches, event)
		})
		previous := replace(gio, iosInputSel(name), imp, "v@:@@")
		if previous == 0 {
			panic("mirage: incompatible Keel iOS touch method: " + name)
		}
		purego.RegisterFunc(&original, uintptr(previous))
	}
}
