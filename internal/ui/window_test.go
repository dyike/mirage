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
	frame := func() *image.RGBA {
		for range 3 {
			gtx := gioapp.NewContext(&h.ops, gioapp.FrameEvent{
				Now: time.Now(), Size: image.Pt(1194, 834),
				Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: h.router.Source(),
				Insets: gioapp.Insets{Top: 32, Bottom: 20, Left: 12, Right: 12},
			})
			content.Layout(gtx)
			h.router.Frame(&h.ops)
		}
		return snapshotHarness(t, h)
	}
	check := func(pixels *image.RGBA, background color.NRGBA, sidebar bool) {
		t.Helper()
		for _, point := range []image.Point{{0, 0}, {600, 10}, {1193, 0}, {0, 833}, {600, 825}, {1193, 833}, {2, 400}, {1190, 400}, {275, 10}, {276, 10}, {275, 825}, {276, 825}} {
			want := background
			if sidebar && point.X < 12+sidebarWidth {
				want = colSidebar
			}
			if got := color.NRGBAModel.Convert(pixels.At(point.X, point.Y)); got != want {
				t.Fatalf("safe area %v: got %v want %v", point, got, want)
			}
		}
	}
	check(frame(), colGround, true)
	toggle := func(name string) *image.RGBA {
		bounds := h.control(t, name, semantic.Button)
		at := f32.Pt(float32(bounds.Min.X+bounds.Dx()/2), float32(bounds.Min.Y+bounds.Dy()/2))
		h.router.Queue(
			pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: at},
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: at, Buttons: pointer.ButtonPrimary},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at},
		)
		return frame()
	}
	check(toggle("Hide sidebar"), colGround, false)
	check(toggle("Show sidebar"), colGround, true)
	a.sess = &sessionView{a: a, screen: touchScreen(), connecting: true}
	check(frame(), black, false)
	a.sess = nil
	check(frame(), colGround, true)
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
		for _, y := range []int{0, size.Y - 1} {
			for _, x := range []int{0, sidebarWidth*2 - 1, sidebarWidth * 2, size.X - 1} {
				want := colGround
				if size.X/2 >= 700 && x < sidebarWidth*2 {
					want = colSidebar
				}
				if got := color.NRGBAModel.Convert(pixels.At(x, y)); got != want {
					t.Fatalf("size=%v pixel=(%d,%d): got=%v want=%v", size, x, y, got, want)
				}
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
					for _, x := range []int{20, 1180} {
						// These columns lie in the page's padding, away from any
						// text, controls, modal surfaces and their shadows.
						want := pixels.RGBAAt(x, 100)
						if want == baseline.RGBAAt(x, 100) {
							t.Fatalf("modal did not dim its page background: x=%d height=%d", x, height)
						}
						for _, y := range []int{0, 10, height - 1, height - 10} {
							if got := pixels.RGBAAt(x, y); got != want {
								t.Fatalf("modal scrim stops at safe area: (%d,%d) got=%v content=%v height=%d", x, y, got, want, height)
							}
						}
					}
				}
				if test.name == "new connection" {
					pixels := frame(834)
					if got := pixels.RGBAAt(550, 55); got != (color.RGBA{R: 0xF7, G: 0xF6, B: 0xF3, A: 255}) {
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
