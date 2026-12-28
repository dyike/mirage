package ui

import (
	"fmt"
	"image"
	"image/color"
	"testing"
	"time"

	gioapp "github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/gpu/headless"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"

	"github.com/dyike/mirage/internal/connection"
)

func TestWindowBackgroundCoversSafeAreasAndChangesWithPage(t *testing.T) {
	a := testApp(t)
	var appearances []bool
	a.appearance = func(dark bool) { appearances = append(appearances, dark) }
	content := a.WindowContent()
	if !content.(*appWindow).FillsWindow() {
		t.Fatal("window wrapper must keep the root's full-window layout")
	}
	h := &appHarness{}
	now := time.Now()
	frame := func() *image.RGBA {
		for range 3 {
			gtx := gioapp.NewContext(&h.ops, gioapp.FrameEvent{
				Now: now, Size: image.Pt(1194, 834),
				Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: h.router.Source(),
				Insets: gioapp.Insets{Top: 32, Bottom: 20, Left: 12, Right: 12},
			})
			content.Layout(gtx)
			h.router.Frame(&h.ops)
		}
		return snapshotHarness(t, h)
	}
	// Every safe-area band must be filled with the same colour as the page
	// just inside it, whatever the page paints. Sampling the reference pixel
	// keeps this test independent of the current palette and drawer scrim.
	check := func(pixels *image.RGBA) {
		t.Helper()
		for _, x := range []int{2, 340, 600, 1170} {
			top := pixels.RGBAAt(x, 34)
			for _, y := range []int{0, 10, 31} {
				if got := pixels.RGBAAt(x, y); got != top {
					t.Fatalf("top safe area (%d,%d): got %v want %v", x, y, got, top)
				}
			}
			bottom := pixels.RGBAAt(x, 812)
			for _, y := range []int{815, 825, 833} {
				if got := pixels.RGBAAt(x, y); got != bottom {
					t.Fatalf("bottom safe area (%d,%d): got %v want %v", x, y, got, bottom)
				}
			}
		}
		for _, y := range []int{60, 400, 780} {
			left := pixels.RGBAAt(4, y)
			for _, x := range []int{0, 1, 2, 11} {
				if got := pixels.RGBAAt(x, y); got != left {
					t.Fatalf("left safe area (%d,%d): got %v want %v", x, y, got, left)
				}
			}
			right := pixels.RGBAAt(1178, y)
			for _, x := range []int{1183, 1190, 1193} {
				if got := pixels.RGBAAt(x, y); got != right {
					t.Fatalf("right safe area (%d,%d): got %v want %v", x, y, got, right)
				}
			}
		}
	}
	toggle := func(name string) *image.RGBA {
		bounds := h.control(t, name, semantic.Button)
		at := f32.Pt(float32(bounds.Min.X+bounds.Dx()/2), float32(bounds.Min.Y+bounds.Dy()/2))
		h.router.Queue(
			pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: at},
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: at, Buttons: pointer.ButtonPrimary},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at},
		)
		frame()
		now = now.Add(sidebarMotionDuration)
		return frame()
	}
	open := frame()
	check(open)
	closed := toggle("Hide sidebar")
	check(closed)
	check(toggle("Show sidebar"))
	if closed.RGBAAt(2, 400) == open.RGBAAt(2, 400) {
		t.Fatalf("drawer backdrop did not change when the sidebar closed")
	}
	a.sess = &sessionView{a: a, screen: touchScreen(), connecting: true}
	session := frame()
	check(session)
	if session.RGBAAt(600, 400) == open.RGBAAt(600, 400) {
		t.Fatal("session page did not repaint the window background")
	}
	a.sess = nil
	check(frame())
	if len(appearances) != 3 || appearances[0] || !appearances[1] || appearances[2] {
		t.Fatalf("status bar appearance did not follow page transitions: %v", appearances)
	}
}

func TestSidebarBackgroundReachesScreenEdgesAtRetinaScale(t *testing.T) {
	for _, size := range []image.Point{{2388, 1668}, {1668, 2388}, {1194, 834}} {
		a := testApp(t)
		content := a.WindowContent()
		var ops op.Ops
		for range 3 {
			content.Layout(gioapp.NewContext(&ops, gioapp.FrameEvent{
				Now: time.Now(), Size: size,
				Metric: unit.Metric{PxPerDp: 2, PxPerSp: 2},
				Insets: gioapp.Insets{Top: 32, Bottom: 20},
			}))
		}
		window, err := headless.NewWindow(size.X, size.Y)
		if err != nil {
			t.Skipf("offscreen rendering unavailable: %v", err)
		}
		pixels := image.NewRGBA(image.Rectangle{Max: size})
		if err := window.Frame(&ops); err != nil {
			window.Release()
			t.Fatal(err)
		}
		err = window.Screenshot(pixels)
		window.Release()
		if err != nil {
			t.Fatal(err)
		}
		if !a.lib.sidebarVisible(float32(size.X)/2, float32(size.Y)/2) {
			// Phone widths use the full-bleed list instead of the drawer.
			continue
		}
		// The drawer backdrop must run edge to edge; the page keeps its own
		// colour beyond the drawer.
		for _, y := range []int{0, size.Y - 1} {
			drawer := color.NRGBAModel.Convert(pixels.At(1, y)).(color.NRGBA)
			page := color.NRGBAModel.Convert(pixels.At(size.X-1, y)).(color.NRGBA)
			for _, x := range []int{0, 1, sidebarWidth*2 - 1} {
				if got := color.NRGBAModel.Convert(pixels.At(x, y)); got != drawer {
					t.Fatalf("size=%v pixel=(%d,%d): got=%v want drawer %v", size, x, y, got, drawer)
				}
			}
			for _, x := range []int{sidebarWidth * 2, size.X - 1} {
				if got := color.NRGBAModel.Convert(pixels.At(x, y)); got != page {
					t.Fatalf("size=%v pixel=(%d,%d): got=%v want page %v", size, x, y, got, page)
				}
			}
			if drawer == page {
				t.Fatalf("size=%v drawer backdrop is indistinguishable from the page", size)
			}
		}
	}
}

func TestModalScrimCoversSafeAreasWithoutDoubleDimming(t *testing.T) {
	for _, test := range []struct {
		name string
		open func(*App)
	}{
		{"new connection", func(a *App) { a.openEditor(connection.Profile{}) }},
		{"edit connection", func(a *App) {
			a.openEditor(connection.Profile{ID: "fixture", Host: "unused.local", Proto: connection.ProtocolMac})
		}},
		{"password prompt", func(a *App) { a.prompt = &prompt{a: a, c: connection.Profile{Host: "unused.local"}} }},
		{"settings", func(a *App) { a.openSettings() }},
		{"delete connection", func(a *App) { a.deleting = &connection.Profile{Name: "Fixture"} }},
		{"stacked dialogs", func(a *App) { a.openEditor(connection.Profile{}); a.openSettings() }},
	} {
		for _, collapsed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/collapsed=%v", test.name, collapsed), func(t *testing.T) {
				a := testApp(t)
				prefs := a.store.Preferences()
				prefs.SidebarCollapsed = collapsed
				if err := a.store.SetPreferences(prefs); err != nil {
					t.Fatal(err)
				}
				content := a.WindowContent()
				h := &appHarness{}
				frame := func(height int) *image.RGBA {
					for range 3 {
						content.Layout(gioapp.NewContext(&h.ops, gioapp.FrameEvent{
							Now: time.Now(), Size: image.Pt(1194, height), Source: h.router.Source(),
							Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
							Insets: gioapp.Insets{Top: 32, Bottom: 20, Left: 12, Right: 12},
						}))
						h.router.Frame(&h.ops)
					}
					return snapshotHarness(t, h)
				}
				baseline := frame(834)
				test.open(a)
				for _, height := range []int{834, 400} {
					pixels := frame(height)
					// A column beside the sheet carries one uniform scrim from the
					// page into the exposed safe bands, never a second layer.
					top, bottom := pixels.RGBAAt(1180, 0), pixels.RGBAAt(1180, height-1)
					for _, y := range []int{0, 10} {
						if got := pixels.RGBAAt(1180, y); got != top {
							t.Fatalf("modal scrim stops at safe area: (1180,%d) got=%v want=%v height=%d", y, got, top, height)
						}
					}
					for _, y := range []int{height - 1, height - 10} {
						if got := pixels.RGBAAt(1180, y); got != bottom {
							t.Fatalf("modal scrim stops at safe area: (1180,%d) got=%v want=%v height=%d", y, got, bottom, height)
						}
					}
					scrim := top
					if !a.isPhoneLayout(1194, float32(height)) && scrim == baseline.RGBAAt(1180, height/2) {
						t.Fatalf("modal did not dim its page background: height=%d", height)
					}
				}
				if test.name == "new connection" {
					pixels := frame(834)
					if got := color.NRGBAModel.Convert(pixels.At(550, 70)); got != colEditor {
						t.Fatalf("safe-area scrim also dimmed the dialog: %v", got)
					}
				}
				a.editor, a.prompt, a.settings, a.deleting = nil, nil, nil, nil
				after := frame(834)
				for _, at := range []image.Point{{20, 10}, {1180, 10}, {20, 825}, {1180, 825}} {
					if after.RGBAAt(at.X, at.Y) != baseline.RGBAAt(at.X, at.Y) {
						t.Fatalf("closing modal left a dimmed safe area: %v", at)
					}
				}
			})
		}
	}
}
