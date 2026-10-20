package app

import "github.com/dyike/keel/gio/io/pointer"

// UIKit touch phases become backend events, not router output events. The
// router converts Move to Drag while pressed and panics on an incoming Drag.
func iosHardwarePointerKind(phase uintptr) (pointer.Kind, bool) {
	switch phase {
	case 0: // UITouchPhaseBegan
		return pointer.Press, true
	case 1: // UITouchPhaseMoved
		return pointer.Move, true
	case 3: // UITouchPhaseEnded
		return pointer.Release, true
	case 4: // UITouchPhaseCancelled
		return pointer.Cancel, true
	default:
		return 0, false
	}
}

// UIEvent's mask still includes the released button in touchesEnded. Track
// transitions so a mouse-up sends the remaining buttons, not that stale mask.
func iosHardwarePointerButtons(held, mask pointer.Buttons, kind pointer.Kind) pointer.Buttons {
	switch kind {
	case pointer.Press:
		return held | mask
	case pointer.Release:
		return held &^ mask
	case pointer.Cancel:
		return 0
	default:
		return held
	}
}
