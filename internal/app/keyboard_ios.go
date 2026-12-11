//go:build ios

package app

import (
	"runtime/cgo"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
)

// Keel 0.3.6's iOS backend only exposes UIKeyInput (committed text,
// backspace and four arrow commands) and direct UITouch events. iPadOS
// keyboards and pointers have richer UIKit events, so inject those events
// into Keel's existing router. They then retain the normal hit testing,
// focus, pointer grabbing and overlay behavior used on desktop platforms.

var iosRemoteKeyboard atomic.Pointer[keyboardCapture]

func newKeyboardCapture() *keyboardCapture {
	capture := &keyboardCapture{}
	iosRemoteKeyboard.Store(capture)
	return capture
}

type iosKeelEventSink interface {
	ProcessEvent(event.Event)
}

func iosInjectEvent(view objc.ID, ev event.Event) bool {
	handle := uintptr(view.Send(iosInputSel("handle")))
	if handle == 0 {
		return false
	}
	// The handle is installed by Keel on GioView. Its concrete window type is
	// private, but its exported ProcessEvent method intentionally has the same
	// event interface used by every platform backend.
	var sink iosKeelEventSink
	func() {
		defer func() { _ = recover() }() // the native view may be tearing down
		sink, _ = cgo.Handle(handle).Value().(iosKeelEventSink)
	}()
	if sink == nil {
		return false
	}
	sink.ProcessEvent(ev)
	return true
}

func iosGioView(responder objc.ID) objc.ID {
	handle := iosInputSel("handle")
	responds := iosInputSel("respondsToSelector:")
	for view := responder; view != 0; view = view.Send(iosInputSel("superview")) {
		if byte(view.Send(responds, handle)) != 0 {
			return view
		}
	}
	return 0
}

var iosPressedKeys = struct {
	sync.Mutex
	names map[uint32]key.Name
}{names: map[uint32]key.Name{}}

func iosPresses(receiver, presses objc.ID, state key.State) bool {
	capture := iosRemoteKeyboard.Load()
	active := capture != nil && capture.isActive()
	view := iosGioView(receiver)
	if active && view == 0 {
		return false
	}
	composing := active && byte(receiver.Send(iosInputSel("respondsToSelector:"), iosInputSel("markedTextRange"))) != 0 &&
		receiver.Send(iosInputSel("markedTextRange")) != 0
	items := presses.Send(iosInputSel("allObjects"))
	handled := false
	for i, count := uintptr(0), uintptr(items.Send(iosInputSel("count"))); i < count; i++ {
		press := items.Send(iosInputSel("objectAtIndex:"), i)
		if byte(press.Send(iosInputSel("respondsToSelector:"), iosInputSel("key"))) == 0 {
			continue
		}
		nativeKey := press.Send(iosInputSel("key"))
		if nativeKey == 0 {
			continue
		}
		usage := uint32(nativeKey.Send(iosInputSel("keyCode")))
		flags := uintptr(nativeKey.Send(iosInputSel("modifierFlags")))
		name, ok := key.Name(""), false
		iosPressedKeys.Lock()
		if state == key.Release {
			name, ok = iosPressedKeys.names[usage]
			delete(iosPressedKeys.names, usage)
		} else if active {
			characters := nativeKey.Send(iosInputSel("charactersIgnoringModifiers"))
			text := ""
			if characters != 0 {
				text = objc.Send[string](characters, iosInputSel("UTF8String"))
			}
			name, ok = iosHardwareKeyName(usage, text)
			if ok && iosCaptureRawKey(usage, flags, composing) {
				iosPressedKeys.names[usage] = name
			} else {
				ok = false
			}
		}
		iosPressedKeys.Unlock()
		if ok {
			// A press captured for the remote must also consume its release,
			// even if focus moved in between. Focus loss already releases the
			// remote key through screen.releaseAll.
			if active {
				iosInjectEvent(view, key.Event{Name: name, Modifiers: iosHardwareModifiers(flags), State: state})
			}
			handled = true
		}
	}
	return handled
}

func iosInstallHardwareKeys(class objc.Class) {
	if class == 0 {
		return
	}
	var addMethod func(objc.Class, objc.SEL, objc.IMP, string) bool
	purego.RegisterLibFunc(&addMethod, purego.RTLD_DEFAULT, "class_addMethod")
	for _, method := range []struct {
		name  string
		state key.State
	}{
		{"pressesBegan:withEvent:", key.Press},
		{"pressesEnded:withEvent:", key.Release},
		{"pressesCancelled:withEvent:", key.Release},
	} {
		name, state := method.name, method.state
		cmd := iosInputSel(name)
		imp := objc.NewIMP(func(self objc.ID, _ objc.SEL, presses, nativeEvent objc.ID) {
			if !iosPresses(self, presses, state) {
				self.SendSuper(cmd, presses, nativeEvent)
			}
		})
		if !addMethod(class, cmd, imp, "v@:@@") {
			panic("mirage: incompatible iOS hardware keyboard method: " + name)
		}
	}
}

func iosPreferRawRemoteKeys(class objc.Class) {
	type keyCommandsMethod func(objc.ID, objc.SEL) objc.ID
	var original keyCommandsMethod
	var replace func(objc.Class, objc.SEL, objc.IMP, string) objc.IMP
	purego.RegisterLibFunc(&replace, purego.RTLD_DEFAULT, "class_replaceMethod")
	cmd := iosInputSel("keyCommands")
	imp := objc.NewIMP(func(self objc.ID, cmd objc.SEL) objc.ID {
		if capture := iosRemoteKeyboard.Load(); capture != nil && capture.isActive() {
			// UIKeyCommand otherwise consumes the four arrow keys before the
			// raw pressesBegan/pressesEnded pair can reach the remote session.
			return 0
		}
		return original(self, cmd)
	})
	previous := replace(class, cmd, imp, "@@:")
	if previous == 0 {
		panic("mirage: incompatible iOS key command method")
	}
	purego.RegisterFunc(&original, uintptr(previous))
}

type iosNativePoint struct{ X, Y float64 }

// pointer.ID is uint16; use its highest value, far outside UIKit's compact
// zero-based touch indexes.
const iosHardwarePointerID pointer.ID = 0xffff

// UIKit delivers pointer callbacks on its main thread.
var iosHardwarePointerButtonsDown pointer.Buttons

func iosPointerPosition(source, view objc.ID) f32.Point {
	p := objc.Send[iosNativePoint](source, iosInputSel("locationInView:"), view)
	scale := objc.Send[float64](view, iosInputSel("contentScaleFactor"))
	return f32.Pt(float32(p.X*scale), float32(p.Y*scale))
}

func iosPointerModifiers(nativeEvent objc.ID) key.Modifiers {
	if nativeEvent == 0 || byte(nativeEvent.Send(iosInputSel("respondsToSelector:"), iosInputSel("modifierFlags"))) == 0 {
		return 0
	}
	return iosHardwareModifiers(uintptr(nativeEvent.Send(iosInputSel("modifierFlags"))))
}

func iosPointerButtons(nativeEvent objc.ID) pointer.Buttons {
	if nativeEvent == 0 || byte(nativeEvent.Send(iosInputSel("respondsToSelector:"), iosInputSel("buttonMask"))) == 0 {
		return 0
	}
	mask := uintptr(nativeEvent.Send(iosInputSel("buttonMask")))
	var buttons pointer.Buttons
	if mask&1 != 0 {
		buttons |= pointer.ButtonPrimary
	}
	if mask&2 != 0 {
		buttons |= pointer.ButtonSecondary
	}
	if mask&4 != 0 {
		buttons |= pointer.ButtonTertiary
	}
	return buttons
}

// iosForwardIndirectPointers emits mouse events for indirect-pointer touches
// and returns a set containing only the direct touches for Keel's original
// touch handler. UIKit can put both kinds in the same callback batch.
func iosForwardIndirectPointers(view, touches, nativeEvent objc.ID) (objc.ID, bool) {
	items := touches.Send(iosInputSel("allObjects"))
	count := uintptr(items.Send(iosInputSel("count")))
	indirect := uintptr(0)
	direct := objc.ID(objc.GetClass("NSMutableSet")).Send(iosInputSel("setWithCapacity:"), count)
	for i := uintptr(0); i < count; i++ {
		touch := items.Send(iosInputSel("objectAtIndex:"), i)
		if uintptr(touch.Send(iosInputSel("type"))) != 3 { // UITouchTypeIndirectPointer
			direct.Send(iosInputSel("addObject:"), touch)
			continue
		}
		indirect++
		kind, ok := iosHardwarePointerKind(uintptr(touch.Send(iosInputSel("phase"))))
		if !ok {
			continue
		}
		timestamp := objc.Send[float64](touch, iosInputSel("timestamp"))
		iosHardwarePointerButtonsDown = iosHardwarePointerButtons(iosHardwarePointerButtonsDown, iosPointerButtons(nativeEvent), kind)
		iosInjectEvent(view, pointer.Event{
			Kind:      kind,
			Source:    pointer.Mouse,
			PointerID: iosHardwarePointerID,
			Position:  iosPointerPosition(touch, view),
			Buttons:   iosHardwarePointerButtonsDown,
			Modifiers: iosPointerModifiers(nativeEvent),
			Time:      time.Duration(timestamp * float64(time.Second)),
		})
	}
	if indirect == 0 {
		return touches, false
	}
	return direct, true
}

func iosInstallPointerRecognizers(class objc.Class) {
	if class == 0 {
		return
	}
	var addMethod func(objc.Class, objc.SEL, objc.IMP, string) bool
	var getAssociated func(objc.ID, uintptr) objc.ID
	var setAssociated func(objc.ID, uintptr, objc.ID, uintptr)
	purego.RegisterLibFunc(&addMethod, purego.RTLD_DEFAULT, "class_addMethod")
	purego.RegisterLibFunc(&getAssociated, purego.RTLD_DEFAULT, "objc_getAssociatedObject")
	purego.RegisterLibFunc(&setAssociated, purego.RTLD_DEFAULT, "objc_setAssociatedObject")

	hoverAction := iosInputSel("mirageHardwareHover:")
	if !addMethod(class, hoverAction, objc.NewIMP(func(view objc.ID, _ objc.SEL, gesture objc.ID) {
		state := uintptr(gesture.Send(iosInputSel("state")))
		kind := pointer.Move
		if state == 3 || state == 5 { // ended or failed
			kind = pointer.Leave
		} else if state == 4 { // cancelled
			kind = pointer.Cancel
		}
		iosInjectEvent(view, pointer.Event{Kind: kind, Source: pointer.Mouse, PointerID: iosHardwarePointerID, Position: iosPointerPosition(gesture, view)})
	}), "v@:@") {
		panic("mirage: incompatible iOS hover action")
	}

	scrollAction := iosInputSel("mirageHardwareScroll:")
	if !addMethod(class, scrollAction, objc.NewIMP(func(view objc.ID, _ objc.SEL, gesture objc.ID) {
		state := uintptr(gesture.Send(iosInputSel("state")))
		if state != 1 && state != 2 { // began or changed
			return
		}
		delta := objc.Send[iosNativePoint](gesture, iosInputSel("translationInView:"), view)
		gesture.Send(iosInputSel("setTranslation:inView:"), iosNativePoint{}, view)
		scale := objc.Send[float64](view, iosInputSel("contentScaleFactor"))
		iosInjectEvent(view, pointer.Event{
			Kind: pointer.Scroll, Source: pointer.Mouse, PointerID: iosHardwarePointerID,
			Position: iosPointerPosition(gesture, view),
			Scroll:   f32.Pt(float32(-delta.X*scale), float32(-delta.Y*scale)),
		})
	}), "v@:@") {
		panic("mirage: incompatible iOS scroll action")
	}

	didMove := iosInputSel("didMoveToWindow")
	if !addMethod(class, didMove, objc.NewIMP(func(view objc.ID, cmd objc.SEL) {
		view.SendSuper(cmd)
		if view.Send(iosInputSel("window")) == 0 || getAssociated(view, uintptr(hoverAction)) != 0 {
			return
		}
		hoverClass := objc.GetClass("UIHoverGestureRecognizer")
		panClass := objc.GetClass("UIPanGestureRecognizer")
		if hoverClass == 0 || panClass == 0 {
			return
		}
		hover := objc.ID(hoverClass).Send(iosInputSel("alloc")).Send(iosInputSel("initWithTarget:action:"), view, hoverAction)
		pointerType := objc.ID(objc.GetClass("NSNumber")).Send(iosInputSel("numberWithUnsignedInteger:"), uintptr(3))
		pointerTypes := objc.ID(objc.GetClass("NSArray")).Send(iosInputSel("arrayWithObject:"), pointerType)
		hover.Send(iosInputSel("setAllowedTouchTypes:"), pointerTypes)
		hover.Send(iosInputSel("setCancelsTouchesInView:"), false)
		view.Send(iosInputSel("addGestureRecognizer:"), hover)
		setAssociated(view, uintptr(hoverAction), hover, 1) // retain nonatomic
		hover.Send(iosInputSel("release"))

		scroll := objc.ID(panClass).Send(iosInputSel("alloc")).Send(iosInputSel("initWithTarget:action:"), view, scrollAction)
		allowed := iosInputSel("setAllowedScrollTypesMask:")
		if byte(scroll.Send(iosInputSel("respondsToSelector:"), allowed)) != 0 {
			scroll.Send(allowed, uintptr(3)) // UIScrollTypeMaskAll
		}
		// A pan recognizer accepts fingers as well as scroll wheels by default.
		// Exclude UITouch input so direct one-finger drags remain remote touch
		// gestures while indirect scrolling still reaches this recognizer.
		empty := objc.ID(objc.GetClass("NSArray")).Send(iosInputSel("array"))
		scroll.Send(iosInputSel("setAllowedTouchTypes:"), empty)
		scroll.Send(iosInputSel("setCancelsTouchesInView:"), false)
		view.Send(iosInputSel("addGestureRecognizer:"), scroll)
		setAssociated(view, uintptr(scrollAction), scroll, 1)
		scroll.Send(iosInputSel("release"))
	}), "v@:") {
		panic("mirage: incompatible iOS pointer installation")
	}
}

func init() {
	if _, err := purego.Dlopen("/System/Library/Frameworks/GameController.framework/GameController", purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil {
		class := objc.ID(objc.GetClass("GCKeyboard"))
		hardwareKeyboardConnected = func() bool { return class != 0 && class.Send(iosInputSel("coalescedKeyboard")) != 0 }
	}
	gio := objc.GetClass("GioView")
	if gio == 0 {
		panic("mirage: Keel iOS input view is unavailable")
	}
	iosPreferRawRemoteKeys(gio)
	iosInstallPointerRecognizers(gio)
}
