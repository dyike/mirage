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
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/io/system"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/locale"
)

type macTestWindow struct{ area [4]float32 }

func (*macTestWindow) Frameless() bool { return true }
func (*macTestWindow) Focused() bool   { return true }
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
			h.frame()
			canvas := h.control(t, "Remote desktop canvas", semantic.Unknown)
			if canvas.Min.Y != 39*density {
				t.Fatalf("second toolbar reserves canvas: %v", canvas)
			}
			for _, expanded := range []bool{false, true} {
				name := h.control(t, "Titlebar device name", semantic.Unknown)
				if delta := name.Min.X + name.Max.X - h.size.X; delta < -1 || delta > 1 {
					t.Fatalf("name moved off center: width=%d expanded=%v name=%v", width, expanded, name)
				}
				sidebar := h.control(t, "Show connections", semantic.Button)
				exit := h.control(t, "Disconnect", semantic.Button)
				menuLabel := "Expand menu"
				if expanded {
					menuLabel = "Collapse menu"
				}
				menu := h.control(t, menuLabel, semantic.Button)
				if sidebar.Min.X < 86*density || sidebar.Max.Y > 39*density || sidebar.Overlaps(name) {
					t.Fatalf("sidebar toggle overlaps traffic lights or name: %v", sidebar)
				}
				if menu.Dx() != 30*density || exit.Dx() != 30*density || menu.Max.X > exit.Min.X || exit.Min.X-menu.Max.X > 4*density || !exit.In(image.Rectangle{Max: h.size}) {
					t.Fatalf("right controls are misplaced: menu=%v exit=%v", menu, exit)
				}
				controls := []image.Rectangle{sidebar, menu, exit}
				if expanded {
					tools := h.control(t, "Desktop toolbar", semantic.Unknown)
					if tools.Max.X > menu.Min.X || tools.Overlaps(name) || tools.Max.Y > 39*density {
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
				if after := h.control(t, "Remote desktop canvas", semantic.Unknown); after != canvas {
					t.Fatal("toolbar toggle resized remote canvas")
				}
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
		if len(s.screen.input.(*recordedInput).q) != 0 {
			t.Fatal("local titlebar clicks reached the remote desktop")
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
		if divider != image.Rect(width-1, 39, width, h.size.Y) || titleDivider != image.Rect(width-1, 0, width, 39) {
			t.Fatalf("divider does not reach window edges: title=%v content=%v", titleDivider, divider)
		}
		pixels := snapshotHarness(t, h)
		for _, at := range []image.Point{{10, 10}, {width - 10, 10}, {width - 1, 0}, {width - 1, 38}, {width - 1, h.size.Y - 1}} {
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
	check(sidebarWidth, colSidebar, colLine)
	h.click(t, "Hide sidebar", semantic.Button)
	if hasSessionControl(h, "Sidebar divider") {
		t.Fatal("collapsed sidebar left a divider")
	}
	s.hideBar, s.sidebarCollapsed = true, true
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
	if !a.lib.sidebarCollapsed() {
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
		if got := color.NRGBAModel.Convert(pixels.At(at.X, at.Y)); got != colGround {
			t.Fatalf("remote=%v: sidebar divider painted over settings at %v: got=%v want=%v", remote, at, got, colGround)
		}
	}
}

func TestMacSidebarMotionKeepsTitlebarAndModalAligned(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	h := &appHarness{root: a.WindowContent(), size: image.Pt(834, 834)}
	now := time.Unix(1000, 0)
	h.frameAt(now)
	a.lib.toggleSessionSidebar()
	h.frameAt(now)
	h.frameAt(now.Add(50 * time.Millisecond))
	content := h.control(t, "Sidebar divider", semantic.Unknown)
	title := h.control(t, "Titlebar sidebar divider", semantic.Unknown)
	reveal := h.control(t, "Sidebar reveal", semantic.Unknown)
	if content.Min.X != title.Min.X || content.Max.X != reveal.Max.X || content.Min.X <= 0 || content.Max.X >= sidebarWidth {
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
	if got := color.NRGBAModel.Convert(pixels.At(at.X, at.Y)); got != colGround {
		t.Fatalf("animated divider painted above modal: got=%v want=%v", got, colGround)
	}
	a.closeSettings()
	h.frameAt(now.Add(210 * time.Millisecond))
	if hasSessionControl(h, "Sidebar divider") || hasSessionControl(h, "Titlebar sidebar divider") {
		t.Fatal("completed animation left a divider behind")
	}
}
