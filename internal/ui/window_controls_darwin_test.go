//go:build !ios

package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/io/system"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/mirage/internal/connection"
)

type macTestWindow struct{ area [4]float32 }

func (*macTestWindow) Frameless() bool            { return true }
func (*macTestWindow) Focused() bool              { return true }
func (*macTestWindow) NativeTitleBarInset() float32 { return 78 }
func (w *macTestWindow) TitleBarArea(x, y, width, height float32) {
	w.area = [4]float32{x, y, width, height}
}
func (*macTestWindow) Minimize()       {}
func (*macTestWindow) ToggleMaximize() {}
func (*macTestWindow) Maximized() bool { return false }
func (*macTestWindow) Close()          {}

func TestMacSessionTitlebarKeepsNameCenteredAndExpandsLeft(t *testing.T) {
	window := &macTestWindow{}
	restore := core.SetCurrentWindow(window)
	defer restore()
	for _, density := range []int{1, 2} {
		s, h := toolbarHarness(t, density)
		s.a.desktop = true
		s.hideBar, s.sidebarCollapsed = true, true
		s.conn.Name = "Studio Mac with a very long name that must be truncated"
		h.root = s.a.WindowContent()
		for _, width := range []int{1280, 1000, 999, 760, 700, 600, 480, 360} {
			h.size = image.Pt(width, 600).Mul(density)
			titleH := int(macTitleBarHeight)
			// With the toolbar open the titlebar is permanent and reserves its
			// 56dp band above the remote canvas matching AppShell's traffic light height.
			s.hideBar = false
			h.frame()
			if canvas := h.control(t, "Remote desktop canvas", semantic.Unknown); canvas.Min.Y != titleH*density {
				t.Fatalf("second toolbar reserves canvas: %v", canvas)
			}
			// Hiding the toolbar lets the session fill the window; hovering the
			// top edge floats the titlebar over the canvas instead.
			s.hideBar, s.sidebarCollapsed = true, true
			h.frame()
			if canvas := h.control(t, "Remote desktop canvas", semantic.Unknown); canvas.Min.Y != 0 {
				t.Fatalf("auto-hidden titlebar still reserved canvas: %v", canvas)
			}
			h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(width*density)/2, 3*float32(density))})
			h.frame()
			canvas := h.control(t, "Remote desktop canvas", semantic.Unknown)
			for _, expanded := range []bool{false, true} {
				name := h.control(t, "Titlebar device name", semantic.Unknown)
				if delta := name.Min.X + name.Max.X - h.size.X; delta < -1 || delta > 1 {
					t.Fatalf("name moved off center: width=%d expanded=%v name=%v", width, expanded, name)
				}
				sidebar := h.control(t, "Show connections", semantic.Button)
				exit := h.control(t, "Disconnect", semantic.Button)
				// The label always reflects the live menu state.
				expanded = !s.hideBar
				menuLabel := "Expand menu"
				if expanded {
					menuLabel = "Collapse menu"
				}
				menu := h.control(t, menuLabel, semantic.Button)
				if sidebar.Min.X < 86*density || sidebar.Max.Y > titleH*density || sidebar.Overlaps(name) {
					t.Fatalf("sidebar toggle overlaps traffic lights or name: %v", sidebar)
				}
				if menu.Dx() != 30*density || exit.Dx() != 30*density || menu.Max.X > exit.Min.X || exit.Min.X-menu.Max.X > 4*density || !exit.In(image.Rectangle{Max: h.size}) {
					t.Fatalf("right controls are misplaced: menu=%v exit=%v", menu, exit)
				}
				controls := []image.Rectangle{sidebar, menu, exit}
				if expanded {
					tools := h.control(t, "Desktop toolbar", semantic.Unknown)
					if tools.Max.X > menu.Min.X || tools.Overlaps(name) || tools.Max.Y > titleH*density {
						t.Fatalf("toolbar must extend left without covering name: tools=%v name=%v", tools, name)
					}
					label := "Display"
					if !hasSessionControl(h, label) {
						label = "More tools"
					}
					controls = append(controls, h.control(t, label, semantic.Button))
				}
				for _, bounds := range controls {
					at := f32.Pt(float32(bounds.Min.X+bounds.Dx()/2), float32(bounds.Min.Y+bounds.Dy()/2))
					if action, ok := h.router.ActionAt(at); ok && action == system.ActionMove {
						t.Fatalf("title control became a drag area: %v", bounds)
					}
				}
				h.click(t, menuLabel, semantic.Button)
				// Expanding pins the titlebar again, so the canvas starts below
				// it; collapsing returns to the floating overlay.
				wantTop := 0
				if !s.hideBar {
					wantTop = titleH * density
				}
				after := h.control(t, "Remote desktop canvas", semantic.Unknown)
				if after.Min.Y != wantTop || after.Dx() != canvas.Dx() {
					t.Fatalf("toolbar toggle misplaced remote canvas: %v want top=%d", after, wantTop)
				}
				s.hideBar, s.sidebarCollapsed = true, true
				h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(width*density)/2, 3*float32(density))})
				h.frame()
			}
		}
		if window.area[2] <= 0 {
			t.Fatal("titlebar has no native drag region")
		}
		for _, label := range []string{locale.Current().Close, locale.Current().Minimize, locale.Current().Maximize} {
			if hasSessionControl(h, label) {
				t.Fatalf("custom titlebar duplicated AppKit's %q button", label)
			}
		}
		// Hover moves over the floating titlebar may pass through, but no
		// button press or key may reach the remote desktop.
		for _, ev := range s.screen.input.(*recordedInput).q {
			if ev.isKey || ev.isScroll || ev.isText || ev.buttons != 0 || !ev.move {
				t.Fatalf("local titlebar input reached the remote desktop: %+v", ev)
			}
		}
	}
}

func TestMacSidebarChromeReachesTopAndMatchesPage(t *testing.T) {
	window := &macTestWindow{}
	restore := core.SetCurrentWindow(window)
	defer restore()
	s, h := toolbarHarness(t, 1)
	a := s.a
	a.desktop = true
	a.sess = nil
	h.root = a.WindowContent()
	h.frame()
	check := func(width int, background, line color.NRGBA) {
		t.Helper()
		divider := h.control(t, "Sidebar divider", semantic.Unknown)
		titleDivider := h.control(t, "Titlebar sidebar divider", semantic.Unknown)
		titleH := int(macTitleBarHeight)
		if divider != image.Rect(width-1, titleH, width, h.size.Y) || titleDivider != image.Rect(width-1, 0, width, titleH) {
			t.Fatalf("divider does not reach window edges: title=%v content=%v", titleDivider, divider)
		}
		pixels := snapshotHarness(t, h)
		for _, at := range []image.Point{{10, 10}, {width - 10, 10}, {width - 1, 0}, {width - 1, titleH - 1}, {width - 1, h.size.Y - 1}} {
			want := background
			if at.X == width-1 {
				want = line
			}
			if got := color.NRGBAModel.Convert(pixels.At(at.X, at.Y)); got != want {
				t.Fatalf("sidebar chrome mismatch at %v: got=%v want=%v", at, got, want)
			}
		}
		if dir := os.Getenv("MIRAGE_DESKTOP_PREVIEW"); dir != "" {
			name := "mac-home.png"
			if a.sess != nil {
				name = "mac-session.png"
			}
			file, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			if err := png.Encode(file, pixels); err != nil {
				t.Fatal(err)
			}
		}
	}
	// On macOS, home uses Keel AppShell with its own native sidebar toggle and resizable divider.
	if _, err := a.store.Put(connection.Profile{Name: "Studio Mac", Host: "studio.local", Proto: connection.ProtocolMac, Favorite: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.Put(connection.Profile{Name: "Build SSH", Host: "build.local", User: "dev", Proto: connection.ProtocolSSH}); err != nil {
		t.Fatal(err)
	}
	h.frame()
	if hasSessionControl(h, locale.Current().Close) || hasSessionControl(h, locale.Current().Minimize) {
		t.Fatal("AppShell drew duplicate traffic lights when macOS owns native titlebar controls")
	}
	if dir := os.Getenv("MIRAGE_DESKTOP_PREVIEW"); dir != "" {
		if file, err := os.Create(filepath.Join(dir, "mac-home.png")); err == nil {
			_ = png.Encode(file, snapshotHarness(t, h))
			file.Close()
		}
	}
	h.click(t, locale.Current().CollapseSidebar, semantic.Button)
	if a.lib.shell == nil || !a.lib.shell.Collapsed() {
		t.Fatal("AppShell did not collapse sidebar")
	}
	s.sidebarCollapsed = true
	a.sess = s
	h.frame()
	h.click(t, "Show connections", semantic.Button)
	check(int(sessionSidebarWidth), colChrome, colChromeKey)
	canvas := s.screen.viewSize
	h.click(t, "Hide connections", semantic.Button)
	if hasSessionControl(h, "Sidebar divider") || canvas != s.screen.viewSize {
		t.Fatal("collapsing sidebar left a divider or resized canvas")
	}
	a.sess = nil
	h.frame()
	if a.lib.shell == nil || !a.lib.shell.Collapsed() {
		t.Fatal("session sidebar changed the home sidebar state")
	}
}

func TestMacSidebarDividerStaysBehindSettings(t *testing.T) {
	for _, remote := range []bool{false, true} {
		s, h := toolbarHarness(t, 1)
		h.size = image.Pt(834, 834)
		a := s.a
		a.desktop = true
		width := sidebarWidth
		if remote {
			width = int(sessionSidebarWidth)
		} else {
			a.sess = nil
		}
		h.root = a.WindowContent()
		a.openSettings()
		h.frame()
		page := h.control(t, "Settings page", semantic.Unknown)
		pixels := snapshotHarness(t, h)
		// The header's top padding is a flat surface crossing the sidebar
		// boundary. No part of the background divider may paint over it.
		at := image.Pt(width-1, page.Min.Y+12)
		if !at.In(page) {
			t.Fatalf("settings does not cover sidebar boundary: %v", page)
		}
		if got := color.NRGBAModel.Convert(pixels.At(at.X, at.Y)); got != colEditor {
			t.Fatalf("remote=%v: sidebar divider painted over settings at %v: got=%v want=%v", remote, at, got, colEditor)
		}
	}
}

func TestMacSidebarMotionKeepsTitlebarAndModalAligned(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	a := s.a
	a.desktop = true
	s.sidebarCollapsed = false
	h.root = a.WindowContent()
	h.size = image.Pt(834, 834)
	now := time.Unix(1000, 0)
	h.frameAt(now)
	a.lib.toggleSessionSidebar()
	h.frameAt(now)
	h.frameAt(now.Add(50 * time.Millisecond))
	content := h.control(t, "Sidebar divider", semantic.Unknown)
	title := h.control(t, "Titlebar sidebar divider", semantic.Unknown)
	reveal := h.control(t, "Sidebar reveal", semantic.Unknown)
	if content.Min.X != title.Min.X || content.Max.X != reveal.Max.X || content.Min.X <= 0 || content.Max.X >= int(sessionSidebarWidth) {
		t.Fatalf("titlebar and body separated during motion: title=%v content=%v reveal=%v", title, content, reveal)
	}
	a.openSettings()
	h.frameAt(now.Add(50 * time.Millisecond))
	page := h.control(t, "Settings page", semantic.Unknown)
	at := image.Pt(content.Min.X, page.Min.Y+12)
	if !at.In(page) {
		t.Fatalf("settings does not cover the moving divider: %v %v", page, at)
	}
	pixels := snapshotHarness(t, h)
	if got := color.NRGBAModel.Convert(pixels.At(at.X, at.Y)); got != colEditor {
		t.Fatalf("animated divider painted above modal: got=%v want=%v", got, colEditor)
	}
	a.closeSettings()
	h.frameAt(now.Add(210 * time.Millisecond))
	if hasSessionControl(h, "Sidebar divider") || hasSessionControl(h, "Titlebar sidebar divider") {
		t.Fatal("completed animation left a divider behind")
	}
}
