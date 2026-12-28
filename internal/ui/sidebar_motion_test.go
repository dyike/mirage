package ui

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

func TestHomeSidebarMotionReversesWithoutJump(t *testing.T) {
	for _, titleNavigation := range []bool{false, true} {
		t.Run(fmt.Sprint(titleNavigation), func(t *testing.T) {
			a := testApp(t)
			a.desktop, a.titleNavigation = true, titleNavigation
			if a.useLibraryShell() {
				t.Skip("macOS home uses Keel AppShell native sidebar")
			}
			h := &appHarness{root: el.Root(a), size: image.Pt(1194, 834)}
			now := time.Unix(1000, 0)
			h.frameAt(now)
			list := h.control(t, "Connection list", semantic.Unknown)
			a.lib.toggleSessionSidebar()
			h.frameAt(now)
			if a.lib.sidebarMotion.Get() != sidebarWidth {
				t.Fatal("collapse jumped directly to its target")
			}
			h.frameAt(now.Add(100 * time.Millisecond))
			mid := a.lib.sidebarMotion.Get()
			if mid <= 0 || mid >= sidebarWidth {
				t.Fatalf("missing intermediate frame: %v", mid)
			}
			// On desktop split view, the detail pane expands smoothly beside the
			// animating sidebar instead of staying covered by an overlay scrim.
			if after := h.control(t, "Connection list", semantic.Unknown); after.Min.X != int(math.Round(float64(mid))) || after.Max.X != h.size.X {
				t.Fatalf("desktop split view did not follow sidebar motion: mid=%v before=%v after=%v", mid, list, after)
			}
			a.lib.toggleSessionSidebar()
			h.frameAt(now.Add(100 * time.Millisecond))
			if a.lib.sidebarMotion.Get() != mid {
				t.Fatal("reversing the transition jumped")
			}
			h.frameAt(now.Add(150 * time.Millisecond))
			if next := a.lib.sidebarMotion.Get(); next <= mid || next >= sidebarWidth {
				t.Fatalf("reversed transition did not reopen smoothly: %v", next)
			}
			h.frameAt(now.Add(100*time.Millisecond + sidebarMotionDuration))
			if a.lib.sidebarMotion.Get() != sidebarWidth || a.lib.sidebarMotion.Animating() {
				t.Fatal("completed sidebar transition kept running")
			}
			// The compact breakpoint closes the drawer without changing the
			// user's preference for the expanded desktop layout.
			h.size.X = 600
			h.frameAt(now.Add(400 * time.Millisecond))
			h.frameAt(now.Add(520 * time.Millisecond))
			h.frameAt(now.Add(700 * time.Millisecond))
			if a.lib.sidebarMotion.Get() != 0 || a.lib.sidebarCollapsed() {
				t.Fatalf("phone layout kept the drawer open: %v", a.lib.sidebarMotion.Get())
			}
			h.size.X = 1194
			h.frameAt(now.Add(900 * time.Millisecond))
			h.frameAt(now.Add(1200 * time.Millisecond))
			if a.lib.sidebarMotion.Get() != sidebarWidth {
				t.Fatal("widening the window did not restore the sidebar")
			}
		})
	}
}

func TestLibraryMotionTracksDetailAndSelection(t *testing.T) {
	for _, desktop := range []bool{false, true} {
		t.Run(fmt.Sprint(desktop), func(t *testing.T) {
			a := testApp(t)
			a.desktop, a.titleNavigation = desktop, desktop
			if desktop && (!a.useLibraryShell() || runtime.GOOS != "darwin") {
				t.Skip("macOS AppShell only")
			}
			for _, name := range []string{"Office", "Studio"} {
				if _, err := a.store.Put(connection.Profile{Name: name, Host: name + ".local", Proto: connection.ProtocolMac}); err != nil {
					t.Fatal(err)
				}
			}
			h := &appHarness{root: el.Root(a), size: image.Pt(1194, 834)}
			now := time.Unix(1000, 0)
			h.frameAt(now)
			if a.lib.selectionMotion.Get() != 1 {
				t.Fatal("first selection should be visible immediately")
			}
			for _, c := range a.store.List() {
				if c.ID != a.lib.selectedID {
					a.lib.selectedID = c.ID
					break
				}
			}
			h.frameAt(now)
			h.frameAt(now.Add(75 * time.Millisecond))
			if p := a.lib.selectionMotion.Get(); p <= 0 || p >= 1 {
				t.Fatalf("selection skipped transition: %v", p)
			}
			now = now.Add(time.Second)
			h.frameAt(now)
			if a.lib.selectionMotion.Animating() {
				t.Fatal("selection did not settle")
			}
			toggle := func() {
				if desktop {
					a.lib.shell.SetCollapsed(!a.lib.shell.Collapsed())
				} else {
					a.lib.toggleSidebarAction()
				}
			}
			toggle()
			h.frameAt(now)
			now = now.Add(100 * time.Millisecond)
			h.frameAt(now)
			reveal := h.control(t, "Sidebar reveal", semantic.Unknown)
			detail := h.control(t, "Connection list", semantic.Unknown)
			if reveal.Max.X <= 0 || reveal.Max.X >= sidebarWidth || detail.Min.X != reveal.Max.X || detail.Max.X != h.size.X {
				t.Fatalf("split moved out of sync: %v %v", reveal, detail)
			}
			toggle()
			h.frameAt(now)
			if got := h.control(t, "Connection list", semantic.Unknown); got != detail {
				t.Fatalf("reversal jumped: %v to %v", detail, got)
			}
			h.frameAt(now.Add(sidebarMotionDuration))
			if got := h.control(t, "Connection list", semantic.Unknown); got.Min.X != sidebarWidth {
				t.Fatalf("did not restore split: %v", got)
			}
		})
	}
}
