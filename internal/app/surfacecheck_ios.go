//go:build ios && !nometal && surfacecheck

package app

import (
	"fmt"
	"runtime/cgo"

	"github.com/ebitengine/purego/objc"
)

// Native component regression: use isolated views, never the user's window,
// to reproduce a keyboard-sized drawable surviving restoration to full height.
func init() {
	baselineClass, err := objc.RegisterClass("MirageSurfaceBaseline", objc.GetClass("GioView"), nil, nil, []objc.MethodDef{
		{Cmd: iosInputSel("layoutSubviews"), Fn: func(_ objc.ID, _ objc.SEL) {}},
	})
	if err != nil {
		panic(err)
	}
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(iosInputSel("new"))
	defer pool.Send(iosInputSel("drain"))
	baseline := objc.ID(baselineClass).Send(iosInputSel("new"))
	defer baseline.Send(iosInputSel("release"))
	view := objc.ID(objc.GetClass("GioView")).Send(iosInputSel("new"))
	defer view.Send(iosInputSel("release"))
	redraw := new(surfaceCheckWindow)
	handle := cgo.NewHandle(redraw)
	defer handle.Delete()
	view.Send(iosInputSel("setHandle:"), uintptr(handle))
	for _, v := range []objc.ID{baseline, view} {
		v.Send(iosInputSel("setContentScaleFactor:"), float64(2))
		v.Send(iosInputSel("setFrame:"), iosInputRect{W: 1194, H: 350})
		v.Send(iosInputSel("layer")).Send(iosInputSel("setDrawableSize:"), iosSurfaceSize{W: 2388, H: 700})
		v.Send(iosInputSel("setFrame:"), iosInputRect{W: 1194, H: 834})
		v.Send(iosInputSel("setNeedsLayout"))
		v.Send(iosInputSel("layoutIfNeeded"))
	}
	// A correctly sized *next* drawable does not mean the previous, shorter
	// image has been replaced. That layout must still request a fresh frame.
	view.Send(iosInputSel("setFrame:"), iosInputRect{W: 1194, H: 834})
	view.Send(iosInputSel("layer")).Send(iosInputSel("setDrawableSize:"), iosSurfaceSize{W: 2388, H: 1668})
	before := redraw.frames
	view.Send(iosInputSel("setNeedsLayout"))
	view.Send(iosInputSel("layoutIfNeeded"))
	if redraw.frames <= before {
		panic("MIRAGE_SURFACE_CHECK: already resized drawable retained a stale presented frame")
	}
	old := objc.Send[iosSurfaceSize](baseline.Send(iosInputSel("layer")), iosInputSel("drawableSize"))
	if old != (iosSurfaceSize{W: 2388, H: 700}) {
		panic(fmt.Sprintf("MIRAGE_SURFACE_CHECK: baseline did not reproduce stale drawable: %v", old))
	}
	for round := range 10 {
		for _, size := range []iosSurfaceSize{{1194, 350}, {1194, 834}, {834, 1194}} {
			view.Send(iosInputSel("setFrame:"), iosInputRect{W: size.W, H: size.H})
			view.Send(iosInputSel("setNeedsLayout"))
			view.Send(iosInputSel("layoutIfNeeded"))
			got := objc.Send[iosSurfaceSize](view.Send(iosInputSel("layer")), iosInputSel("drawableSize"))
			want := iosSurfaceSize{W: size.W * 2, H: size.H * 2}
			if got != want {
				panic(fmt.Sprintf("MIRAGE_SURFACE_CHECK: round %d drawable %v, want %v", round, got, want))
			}
		}
	}
	fmt.Println("MIRAGE_SURFACE_CHECK: PASS (baseline retains stale dimensions; 30 keyboard/rotation size changes match pixels; already resized drawable also requests a fresh frame)")
}

type surfaceCheckWindow struct{ frames int }

func (w *surfaceCheckWindow) Invalidate() { w.frames++ }
