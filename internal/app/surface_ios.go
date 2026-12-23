//go:build ios && !nometal

package app

import (
	"fmt"
	"image"
	"os"
	"sync/atomic"

	"github.com/dyike/keel/ui/core"
	"github.com/ebitengine/purego/objc"
)

type iosSurfaceSize struct{ W, H float64 }

var iosSafeCanvas atomic.Pointer[image.Point]
var iosSurfaceRestorer objc.ID
var iosSurfaceTrace = os.Getenv("MIRAGE_SURFACE_TRACE") == "1"

// Keel 0.4.0 resizes its Metal drawable only during context.Refresh. UIKit can
// restore the view's full bounds while the keyboard is dismissed as a session
// closes. Keep the native surface in agreement even if no sync frame follows.
func init() {
	unobscuredCanvas = func() image.Point {
		if size := iosSafeCanvas.Load(); size != nil {
			return *size
		}
		return image.Point{}
	}
	view := objc.GetClass("GioView")
	if view == 0 || !view.AddMethod(iosInputSel("layoutSubviews"), objc.NewIMP(func(self objc.ID, cmd objc.SEL) {
		self.SendSuper(cmd)
		iosSyncSurface(self)
		// drawableSize describes the next drawable, not the image Core
		// Animation is currently displaying. Repaint after layout even when
		// the backend already resized it: its last presented frame may still
		// have the keyboard's shorter dimensions.
		iosInvalidateSurface(self)
	}), "v@:") {
		panic("mirage: incompatible Keel iOS surface layout")
	}
	iosInstallSurfaceRestorer()
}

func iosInstallSurfaceRestorer() {
	var keyboard keyboardLayoutState
	queue := func(self objc.ID) {
		selector := iosInputSel("restoreSurfaces")
		objc.ID(objc.GetClass("NSObject")).Send(iosInputSel("cancelPreviousPerformRequestsWithTarget:selector:object:"), self, selector, objc.ID(0))
		// Finish the keyboard notification/animation transaction first.
		self.Send(iosInputSel("performSelector:withObject:afterDelay:"), selector, objc.ID(0), float64(0))
	}
	class, err := objc.RegisterClass("MirageSurfaceRestorer", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: iosInputSel("keyboardWillShow:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			keyboard.willShow()
			queue(self)
		}},
		{Cmd: iosInputSel("keyboardDidShow:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			keyboard.didShow()
			queue(self)
		}},
		{Cmd: iosInputSel("keyboardFrameChanged:"), Fn: func(self objc.ID, _ objc.SEL, note objc.ID) {
			if note != 0 {
				if info := note.Send(iosInputSel("userInfo")); info != 0 {
					if val := info.Send(iosInputSel("objectForKey:"), iosInputString("UIKeyboardFrameEndUserInfoKey")); val != 0 {
						rect := objc.Send[iosInputRect](val, iosInputSel("CGRectValue"))
						screen := objc.ID(objc.GetClass("UIScreen")).Send(iosInputSel("mainScreen"))
						if screen != 0 {
							bounds := objc.Send[iosInputRect](screen, iosInputSel("bounds"))
							keyboard.frameChanged(rect.W > 0 && rect.H > 0 && rect.Y < bounds.Y+bounds.H-1)
						}
					}
				}
			}
			queue(self)
		}},
		{Cmd: iosInputSel("keyboardWillHide:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			keyboard.willHide()
		}},
		{Cmd: iosInputSel("keyboardDidHide:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) {
			if keyboard.didHide() {
				queue(self)
			}
		}},
		{Cmd: iosInputSel("sceneDidActivate:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { queue(self) }},
		{Cmd: iosInputSel("restoreSurfaces"), Fn: func(_ objc.ID, _ objc.SEL) {
			resetKeyboard := keyboard.takeHidden()
			application := objc.ID(objc.GetClass("UIApplication")).Send(iosInputSel("sharedApplication"))
			scenes := application.Send(iosInputSel("connectedScenes")).Send(iosInputSel("allObjects"))
			for i, n := uintptr(0), uintptr(scenes.Send(iosInputSel("count"))); i < n; i++ {
				scene := scenes.Send(iosInputSel("objectAtIndex:"), i)
				if scene.Send(iosInputSel("activationState")) != 0 || scene.Send(iosInputSel("respondsToSelector:"), iosInputSel("windows")) == 0 {
					continue
				}
				windows := scene.Send(iosInputSel("windows"))
				for j, count := uintptr(0), uintptr(windows.Send(iosInputSel("count"))); j < count; j++ {
					controller := windows.Send(iosInputSel("objectAtIndex:"), j).Send(iosInputSel("rootViewController"))
					if controller.Send(iosInputSel("isKindOfClass:"), objc.GetClass("GioViewController")) == 0 {
						continue
					}
					if resetKeyboard {
						// Keel's own handler clears its cached keyboard height.
						// A newer show has already invalidated any stale hide.
						controller.Send(iosInputSel("keyboardWillHide:"), objc.ID(0))
					}
					root := controller.Send(iosInputSel("view"))
					root.Send(iosInputSel("setNeedsLayout"))
					root.Send(iosInputSel("layoutIfNeeded"))
					iosRestoreSurfaceViews(root)
				}
			}
		}},
	})
	if err != nil {
		panic(err)
	}
	iosSurfaceRestorer = objc.ID(class).Send(iosInputSel("new"))
	center := objc.ID(objc.GetClass("NSNotificationCenter")).Send(iosInputSel("defaultCenter"))
	for _, notice := range []struct{ name, selector string }{
		{"UIKeyboardWillShowNotification", "keyboardWillShow:"},
		{"UIKeyboardDidShowNotification", "keyboardDidShow:"},
		{"UIKeyboardWillChangeFrameNotification", "keyboardFrameChanged:"},
		{"UIKeyboardDidChangeFrameNotification", "keyboardFrameChanged:"},
		{"UIKeyboardWillHideNotification", "keyboardWillHide:"},
		{"UIKeyboardDidHideNotification", "keyboardDidHide:"},
		{"UISceneDidActivateNotification", "sceneDidActivate:"},
	} {
		center.Send(iosInputSel("addObserver:selector:name:object:"), iosSurfaceRestorer, iosInputSel(notice.selector), iosInputString(notice.name), objc.ID(0))
	}
}

func iosRestoreSurfaceViews(view objc.ID) {
	if view.Send(iosInputSel("isKindOfClass:"), objc.GetClass("GioView")) != 0 {
		iosSyncSurface(view)
		iosInvalidateSurface(view)
		if iosSurfaceTrace {
			bounds := objc.Send[iosInputRect](view, iosInputSel("bounds"))
			layer := view.Send(iosInputSel("layer"))
			drawable := objc.Send[iosSurfaceSize](layer, iosInputSel("drawableSize"))
			fmt.Printf("MIRAGE_SURFACE_TRACE restored bounds=%gx%g scale=%g drawable=%gx%g\n", bounds.W, bounds.H, objc.Send[float64](view, iosInputSel("contentScaleFactor")), drawable.W, drawable.H)
		}
		return
	}
	children := view.Send(iosInputSel("subviews"))
	for i, n := uintptr(0), uintptr(children.Send(iosInputSel("count"))); i < n; i++ {
		iosRestoreSurfaceViews(children.Send(iosInputSel("objectAtIndex:"), i))
	}
}

func iosSyncSurface(view objc.ID) bool {
	layer := view.Send(iosInputSel("layer"))
	if byte(layer.Send(iosInputSel("isKindOfClass:"), objc.GetClass("CAMetalLayer"))) == 0 {
		return false
	}
	// UIKit can composite the previous drawable between a keyboard-induced
	// bounds change and the next Metal present. Keep those pixels anchored
	// at their original size through that transition.
	const UIViewContentModeTopLeft = 9
	if view.Send(iosInputSel("contentMode")) != UIViewContentModeTopLeft {
		view.Send(iosInputSel("setContentMode:"), uintptr(UIViewContentModeTopLeft))
	}
	bounds := objc.Send[iosInputRect](view, iosInputSel("bounds"))
	scale := objc.Send[float64](view, iosInputSel("contentScaleFactor"))
	// Keel shortens the drawing view for the IME. Its parent still
	// describes the actual window, including after rotation or multitasking.
	if parent := view.Send(iosInputSel("superview")); parent != 0 {
		guide := parent.Send(iosInputSel("safeAreaLayoutGuide"))
		frame := objc.Send[iosInputRect](guide, iosInputSel("layoutFrame"))
		size := iosSurfacePixels(frame.W, frame.H, scale)
		if prev := iosSafeCanvas.Load(); prev == nil || *prev != size {
			iosSafeCanvas.Store(&size)
		}
	}
	pixels := iosSurfacePixels(bounds.W, bounds.H, scale)
	if pixels.X == 0 || pixels.Y == 0 {
		return false
	}
	current := objc.Send[iosSurfaceSize](layer, iosInputSel("drawableSize"))
	want := iosSurfaceSize{W: float64(pixels.X), H: float64(pixels.Y)}
	if current == want && objc.Send[float64](layer, iosInputSel("contentsScale")) == scale {
		return false
	}
	transaction := objc.ID(objc.GetClass("CATransaction"))
	transaction.Send(iosInputSel("begin"))
	transaction.Send(iosInputSel("setDisableActions:"), true)
	layer.Send(iosInputSel("setContentsScale:"), scale)
	layer.Send(iosInputSel("setDrawableSize:"), want)
	transaction.Send(iosInputSel("commit"))
	return true
}

func iosInvalidateSurface(_ objc.ID) {
	// Purego Keel windows do not expose a cgo.Handle property on GioView.
	// Schedule an async frame update off UIKit's main thread so Metal presents
	// a fresh drawable matching the updated bounds after keyboard transitions.
	go core.Update(func() {})
}
