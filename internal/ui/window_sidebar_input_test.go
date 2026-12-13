package ui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/io/system"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/locale"
)

type sidebarInputWindow struct {
	area                         [4]float32
	maximizes, minimizes, closes int
}

func (*sidebarInputWindow) Frameless() bool { return true }
func (*sidebarInputWindow) Focused() bool   { return true }
func (w *sidebarInputWindow) TitleBarArea(x, y, width, height float32) {
	w.area = [4]float32{x, y, width, height}
}
func (w *sidebarInputWindow) Minimize()       { w.minimizes++ }
func (w *sidebarInputWindow) ToggleMaximize() { w.maximizes++ }
func (*sidebarInputWindow) Maximized() bool   { return false }
func (w *sidebarInputWindow) Close()          { w.closes++ }

func TestWindowSidebarDoubleClickNeverChangesWindowSize(t *testing.T) {
	for _, remote := range []bool{false, true} {
		for _, density := range []float32{1, 1.5, 2} {
			t.Run(fmt.Sprintf("remote=%v/scale=%g", remote, density), func(t *testing.T) {
				a := testApp(t)
				a.desktop = true
				if remote {
					a.sess = &sessionView{a: a, screen: touchScreen(), hideBar: true}
				}
				h := &appHarness{root: a.WindowContent(), size: image.Pt(int(834*density), int(600*density)),
					metric: unit.Metric{PxPerDp: density, PxPerSp: density}}
				if !a.titleNavigation {
					t.Skip("platform uses native titlebar outside app controls")
				}
				window := &sidebarInputWindow{}
				restore := core.SetCurrentWindow(window)
				defer restore()
				now := time.Unix(1000, 0)
				h.frameAt(now)
				if remote {
					h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(h.size.X/2), 2*density)})
					h.frameAt(now)
				}
				button := func() image.Rectangle {
					if !remote && a.useLibraryShell() {
						if a.lib.shell != nil && a.lib.shell.Collapsed() {
							return h.control(t, locale.Current().ExpandSidebar, semantic.Button)
						}
						return h.control(t, locale.Current().CollapseSidebar, semantic.Button)
					}
					label := "Hide sidebar"
					if remote {
						label = "Hide connections"
					}
					if a.lib.sidebarCollapsed() {
						label = "Show sidebar"
						if remote {
							label = "Show connections"
						}
					}
					return h.control(t, label, semantic.Button)
				}
				useShell := !remote && a.useLibraryShell()
				checkRegions := func() {
					t.Helper()
					bounds := button()
					area := window.area
					drag := image.Rect(int(area[0]*density), int(area[1]*density), int((area[0]+area[2])*density), int((area[1]+area[3])*density))
					if bounds.Overlaps(drag) {
						t.Fatalf("sidebar overlaps native double-click region: button=%v region=%v", bounds, drag)
					}
					at := f32.Pt(float32(bounds.Min.X+bounds.Dx()/2), float32(bounds.Min.Y+bounds.Dy()/2))
					if action, ok := h.router.ActionAt(at); ok && action == system.ActionMove {
						t.Fatal("sidebar button became a window drag handle")
					}
					if useShell {
						if drag.Dx() <= 0 || drag.Dy() <= 0 {
							t.Fatalf("AppShell did not publish titlebar drag area: %v", drag)
						}
						return
					}
					blank := f32.Pt(float32(drag.Min.X)+2*density, float32(drag.Min.Y+drag.Dy()/2))
					if action, ok := h.router.ActionAt(blank); !ok || action != system.ActionMove {
						t.Fatal("blank titlebar lost window dragging")
					}
				}
				checkRegions()
				for click := 0; click < 2; click++ {
					bounds := button()
					at := f32.Pt(float32(bounds.Min.X+bounds.Dx()/2), float32(bounds.Min.Y+bounds.Dy()/2))
					elapsed := time.Duration(click) * 100 * time.Millisecond
					h.router.Queue(
						pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: at, Buttons: pointer.ButtonPrimary, Time: time.Second + elapsed},
						pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at, Time: time.Second + elapsed + 10*time.Millisecond},
					)
					h.frameAt(now.Add(elapsed))
					h.frameAt(now.Add(elapsed + 50*time.Millisecond))
					checkRegions()
				}
				h.frameAt(now.Add(400 * time.Millisecond))
				checkRegions()
				if window.maximizes != 0 || window.minimizes != 0 || a.lib.sidebarCollapsed() {
					t.Fatalf("double click changed the window or lost sidebar clicks: zoom=%d minimize=%d collapsed=%v", window.maximizes, window.minimizes, a.lib.sidebarCollapsed())
				}
			})
		}
	}
}

func TestNativeTitlebarRoutesBothClicksAndReleaseOutsideButton(t *testing.T) {
	regions := titlebarControls(image.Rect(172, 7, 236, 71), image.Rect(2400, 7, 2520, 71), 2)
	if !regions.contains(102, 19) || !regions.contains(1220, 19) || regions.contains(20, 19) || regions.contains(400, 19) {
		t.Fatal("native routing did not separate app controls, traffic lights and blank titlebar")
	}
	var capture titlebarMouseCapture
	const view = uintptr(42)
	for click := 0; click < 2; click++ {
		if target := capture.target(titlebarMouseDown, view, regions.contains(102, 19)); target != view {
			t.Fatalf("click %d would reach NSWindow instead of the sidebar", click+1)
		}
		// The sidebar can animate or the pointer can leave while pressed.
		if target := capture.target(titlebarMouseDrag, view, false); target != view {
			t.Fatal("drag outside the button lost the control's press sequence")
		}
		if target := capture.target(titlebarMouseUp, view, false); target != view || capture.view != 0 {
			t.Fatal("release outside the button was not delivered and cleared")
		}
	}
}

func TestNativeTitlebarLeavesOtherWindowActionsUntouched(t *testing.T) {
	var capture titlebarMouseCapture
	const view = uintptr(42)
	if capture.target(titlebarMouseDown, view, false) != 0 ||
		capture.target(titlebarMouseDrag, view, true) != 0 ||
		capture.target(titlebarMouseUp, view, true) != 0 {
		t.Fatal("native titlebar/traffic-light gesture was intercepted after entering a control")
	}
	capture.target(titlebarMouseDown, view, true)
	if capture.target(titlebarMouseUp, 99, false) != 0 || capture.view != 0 {
		t.Fatal("release from a different window was forwarded or left a captured view")
	}
	if capture.target(titlebarMouseUp, view, true) != 0 {
		t.Fatal("release without a press was forwarded")
	}
}

func TestExternalTitlebarCloseMirage(t *testing.T) {
	for _, mode := range []string{"library", "ssh", "desktop"} {
		t.Run(mode, func(t *testing.T) {
			s, h := toolbarHarness(t, 1)
			a := s.a
			a.desktop, a.externalTitlebar = true, true
			if mode == "library" {
				a.sess = nil
			}
			if mode == "ssh" {
				sshTabModel(t, a, "Shell", "host")
			}
			h.root = a.WindowContent()
			if !a.unifiedNavigation() {
				t.Skip("requires unified desktop navigation")
			}
			w := &sidebarInputWindow{}
			defer core.SetCurrentWindow(w)()
			h.size = image.Pt(600, 640)
			h.frame()
			b := h.control(t, "Close Mirage", semantic.Button)
			if b.Max.X < 550 || b.Max.Y > 56 {
				t.Fatalf("misplaced window close button: %v", b)
			}
			before := a.sess
			h.click(t, "Close Mirage", semantic.Button)
			if w.closes != 1 || before != a.sess {
				t.Fatalf("expected one native close request, got %d", w.closes)
			}
		})
	}
}

func TestSessionSidebarMatchesLibraryToggle(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	a.externalTitlebar = false
	h := &appHarness{root: a.WindowContent(), size: image.Pt(1116, 826)}
	if !a.useLibraryShell() {
		t.Skip("requires the desktop AppShell")
	}
	h.frame()
	// Compare the silhouette relative to each bar's own background.
	mask := func(label string) []bool {
		t.Helper()
		r := h.control(t, label, semantic.Button)
		if r.Size() != image.Pt(32, 32) {
			t.Fatalf("%s button bounds %v", label, r)
		}
		img := snapshotHarness(t, h)
		bg := img.RGBAAt(r.Min.X, r.Min.Y)
		var pixels []bool
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				diff := int(img.RGBAAt(x, y).R) - int(bg.R)
				pixels = append(pixels, diff > 12 || diff < -12)
			}
		}
		return pixels
	}
	home := mask(locale.Current().CollapseSidebar)
	s, _, _ := sshTabModel(t, a, "Shell", "host")
	s.sidebarCollapsed = false
	h.frame()
	for i, ink := range mask("Hide connections") {
		if ink != home[i] {
			t.Fatalf("sidebar toggle differs at (%d,%d)", i%32, i/32)
		}
	}
}
