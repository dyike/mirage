//go:build darwin && !ios

package ui

import (
	"image"
	"log"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/dyike/keel/ui/core"
	keelwindow "github.com/dyike/keel/ui/window"
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type titlebarPoint struct{ X, Y float64 }
type titlebarSize struct{ Width, Height float64 }
type titlebarRect struct {
	Origin titlebarPoint
	Size   titlebarSize
}

var nativeTitlebarControls struct {
	regions atomic.Pointer[titlebarControlRegions]
	install sync.Once
}

type titlebarPointerBindings struct {
	queue     uintptr
	dispatch  func(uintptr, objc.Block)
	point     func(objc.ID, objc.SEL) titlebarPoint
	convert   func(objc.ID, objc.SEL, titlebarPoint, objc.ID) titlebarPoint
	rect      func(objc.ID, objc.SEL) titlebarRect
	selectors map[string]objc.SEL
}

func (b *titlebarPointerBindings) send(object objc.ID, selector string, args ...any) objc.ID {
	return object.Send(b.selectors[selector], args...)
}

func loadTitlebarPointerBindings() (*titlebarPointerBindings, error) {
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		return nil, err
	}
	lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	dispatch, err := purego.Dlopen("/usr/lib/system/libdispatch.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	b := &titlebarPointerBindings{selectors: map[string]objc.SEL{}}
	b.queue, err = purego.Dlsym(dispatch, "_dispatch_main_q")
	if err != nil {
		return nil, err
	}
	purego.RegisterLibFunc(&b.dispatch, dispatch, "dispatch_async")
	purego.RegisterLibFunc(&b.point, lib, "objc_msgSend")
	purego.RegisterLibFunc(&b.convert, lib, "objc_msgSend")
	getter := "objc_msgSend"
	if runtime.GOARCH == "amd64" {
		getter = "objc_msgSend_stret"
	}
	purego.RegisterLibFunc(&b.rect, lib, getter)
	for _, name := range []string{"type", "window", "contentView", "isKindOfClass:", "isFlipped", "bounds", "locationInWindow", "convertPoint:fromView:", "retain", "release", "mouseDown:", "mouseUp:", "mouseDragged:", "addLocalMonitorForEventsMatchingMask:handler:"} {
		b.selectors[name] = objc.RegisterName(name)
	}
	return b, nil
}

func syncNativeTitlebarControls(window core.WindowControls, navigation, tools image.Rectangle, scale float32) {
	if _, native := window.(*keelwindow.Window); !native {
		return // Headless/test windows have no AppKit event stream.
	}
	regions := titlebarControls(navigation, tools, scale)
	nativeTitlebarControls.regions.Store(&regions)
	nativeTitlebarControls.install.Do(func() {
		b, err := loadTitlebarPointerBindings()
		if err != nil {
			log.Printf("titlebar control input: %v", err)
			return
		}
		install := objc.NewBlock(func(_ objc.Block) { b.installMonitor() })
		b.dispatch(b.queue, install)
		install.Release()
	})
}

func (b *titlebarPointerBindings) installMonitor() {
	var capture titlebarMouseCapture // Accessed only on AppKit's main thread.
	gio := objc.GetClass("GioView")
	monitor := objc.NewBlock(func(_ objc.Block, event objc.ID) objc.ID {
		kind := int(b.send(event, "type"))
		view := b.send(b.send(event, "window"), "contentView")
		if view != 0 && b.send(view, "isKindOfClass:", gio) == 0 {
			view = 0
		}
		overControl := false
		if kind == titlebarMouseDown && view != 0 {
			point := b.convert(view, b.selectors["convertPoint:fromView:"], b.point(event, b.selectors["locationInWindow"]), 0)
			if b.send(view, "isFlipped") == 0 {
				point.Y = b.rect(view, b.selectors["bounds"]).Size.Height - point.Y
			}
			if regions := nativeTitlebarControls.regions.Load(); regions != nil {
				overControl = regions.contains(point.X, point.Y)
			}
		}
		previous := capture.view
		target := capture.target(kind, uintptr(view), overControl)
		if capture.view != previous {
			if capture.view != 0 {
				b.send(objc.ID(capture.view), "retain")
			}
			if previous != 0 {
				defer b.send(objc.ID(previous), "release")
			}
		}
		if target == 0 {
			return event // Native traffic lights and blank titlebar keep their behavior.
		}
		method := "mouseDown:"
		if kind == titlebarMouseUp {
			method = "mouseUp:"
		} else if kind == titlebarMouseDrag {
			method = "mouseDragged:"
		}
		// NSWindow can handle a transparent titlebar press before Gio sees
		// it, even when hitTest returns GioView. Deliver custom controls'
		// complete mouse sequence directly; consuming it prevents native zoom.
		b.send(objc.ID(target), method, event)
		return 0
	})
	defer monitor.Release()
	token := b.send(objc.ID(objc.GetClass("NSEvent")), "addLocalMonitorForEventsMatchingMask:handler:", uintptr(1<<titlebarMouseDown|1<<titlebarMouseUp|1<<titlebarMouseDrag), monitor)
	b.send(token, "retain") // The monitor lives for this single-window application's lifetime.
}
