//go:build (windows || linux) && !android

package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/core"
)

func TestDesktopUnifiedSessionTitlebar(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	s.conn.Name = "Studio Mac with a very long device name that must be truncated"
	s.hideBar, s.sidebarCollapsed = true, true
	h.root = s.a.WindowContent()
	w := &desktopTestWindow{}
	restore := core.SetCurrentWindow(w)
	defer restore()
	for _, size := range []image.Point{{1280, 840}, {480, 480}} {
		h.size = size
		h.frame()
		if s.a.unifiedNavigation() {
			tabs := h.control(t, "Session tabs", semantic.Unknown)
			tools := h.control(t, "Session tools", semantic.Button)
			canvas := h.control(t, "Remote desktop canvas", semantic.Unknown)
			if tabs.Max.X > tools.Min.X || tabs.Max.Y > canvas.Min.Y || hasSessionControl(h, "Disconnect") {
				t.Fatalf("invalid unified titlebar: %v %v %v", tabs, tools, canvas)
			}
			h.click(t, "Session tools", semantic.Button)
			h.control(t, "Session controls", semantic.Unknown)
			h.click(t, "Session tools", semantic.Button)
			continue
		}
		// With tools collapsed and pointer away, the titlebar auto-hides so
		// the remote desktop uses 100% of the window height without black bars.
		canvas := h.control(t, "Remote desktop canvas", semantic.Unknown)
		if canvas.Min.Y != 0 || canvas.Dy() != size.Y {
			t.Fatalf("auto-hide titlebar still reserved canvas space: %v size=%v", canvas, size)
		}
		// Hovering the top edge reveals the floating titlebar without resizing the canvas.
		h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(size.X/2), 2)})
		h.frame()
		name := h.control(t, "Titlebar device name", semantic.Unknown)
		if name.Dx() > 180 {
			t.Fatalf("device name exceeded its width limit: %v", name)
		}
		group := h.control(t, "Centered session controls", semantic.Unknown)
		offset := group.Min.X + group.Max.X - size.X
		if size.X >= 700 && (offset < -2 || offset > 2) {
			t.Fatalf("session group is not centered: %v", group)
		}
		if revealed := h.control(t, "Remote desktop canvas", semantic.Unknown); revealed != canvas {
			t.Fatalf("hovering titlebar resized remote canvas: before=%v after=%v", canvas, revealed)
		}
		brand := h.control(t, "Mirage brand", semantic.Unknown)
		toggle := h.control(t, "Show connections", semantic.Button)
		if brand.Max.X > toggle.Min.X {
			t.Fatal("Mirage must precede sidebar toggle")
		}
		checkExit := func() {
			exit := h.control(t, "Disconnect", semantic.Button)
			if exit.Max.Y > 39 || !exit.In(image.Rectangle{Max: size}) {
				t.Fatalf("disconnect hidden: %v", exit)
			}
		}
		checkExit()
		h.click(t, "Expand menu", semantic.Button)
		menu := h.control(t, "Collapse menu", semantic.Button)
		exit := h.control(t, "Disconnect", semantic.Button)
		if menu.Max.X > exit.Min.X || exit.Min.X-menu.Max.X > 4 {
			t.Fatal("toolbar toggle must sit immediately before disconnect")
		}
		centeredName := h.control(t, "Titlebar device name", semantic.Unknown)
		if size.X >= 700 && centeredName.Min.X+centeredName.Max.X != size.X {
			t.Fatal("expanding toolbar moved device name off center")
		}
		tools := h.control(t, "Desktop toolbar", semantic.Unknown)
		if tools.Max.X > menu.Min.X {
			t.Fatal("tools must expand leftwards from the toggle")
		}
		if tools.Max.Y > 39 {
			t.Fatal("session tools did not move into titlebar")
		}
		checkExit()
		h.click(t, "Collapse menu", semantic.Button)
		if after := h.control(t, "Remote desktop canvas", semantic.Unknown); after != canvas {
			t.Fatal("tool toggle resized remote canvas")
		}
		// Moving the pointer away hides the titlebar again.
		h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(size.X/2), 200)})
		h.frame()
		if hasSessionControl(h, "Disconnect") {
			t.Fatal("titlebar did not auto-hide after moving pointer away")
		}
	}
}

func TestDesktopHomeAndSessionSidebarsAreIndependent(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	_ = a.WindowContent()
	prefs := a.store.Preferences()
	prefs.SidebarCollapsed = true
	if err := a.store.SetPreferences(prefs); err != nil {
		t.Fatal(err)
	}
	if !a.lib.sidebarVisible(1200, 840) {
		t.Fatal("home must start expanded even after old collapsed preference")
	}
	a.sess = &sessionView{a: a, sidebarCollapsed: true}
	if !a.lib.sidebarCollapsed() {
		t.Fatal("session must start collapsed")
	}
	a.lib.toggleSessionSidebar()
	if a.lib.sidebarCollapsed() {
		t.Fatal("session toggle did not expand")
	}
	a.lib.toggleSessionSidebar()
	a.sess = nil
	if !a.lib.sidebarVisible(1200, 840) {
		t.Fatal("session collapse changed home sidebar")
	}
}
