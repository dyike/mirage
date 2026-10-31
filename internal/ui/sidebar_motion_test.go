package ui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
)

func TestHomeSidebarMotionResizesContentAndReversesWithoutJump(t *testing.T) {
	for _, titleNavigation := range []bool{false, true} {
		t.Run(fmt.Sprint(titleNavigation), func(t *testing.T) {
			a := testApp(t)
			a.desktop, a.titleNavigation = true, titleNavigation
			h := &appHarness{root: el.Root(a), size: image.Pt(1194, 834)}
			now := time.Unix(1000, 0)
			h.frameAt(now)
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
			reveal := h.control(t, "Sidebar reveal", semantic.Unknown)
			header := h.control(t, "Connection header", semantic.Unknown)
			if header.Min.X != reveal.Max.X || reveal.Dx() >= sidebarWidth {
				t.Fatalf("content did not follow the moving sidebar: reveal=%v header=%v", reveal, header)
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
			h.frameAt(now.Add(310 * time.Millisecond))
			if a.lib.sidebarMotion.Get() != sidebarWidth || a.lib.sidebarMotion.Animating() {
				t.Fatal("completed sidebar transition kept running")
			}
			// The compact breakpoint uses the same transition without changing
			// the user's preference for the expanded desktop layout.
			h.size.X = 600
			h.frameAt(now.Add(400 * time.Millisecond))
			h.frameAt(now.Add(500 * time.Millisecond))
			if extent := a.lib.sidebarMotion.Get(); extent <= 0 || extent >= sidebarWidth {
				t.Fatalf("automatic collapse did not animate: %v", extent)
			}
			h.frameAt(now.Add(610 * time.Millisecond))
			if a.lib.sidebarMotion.Get() != 0 || a.lib.sidebarCollapsed() || hasSessionControl(h, "Sidebar reveal") {
				t.Fatal("automatic collapse left a sidebar or changed the preference")
			}
			h.size.X = 1194
			h.frameAt(now.Add(700 * time.Millisecond))
			h.frameAt(now.Add(910 * time.Millisecond))
			if a.lib.sidebarMotion.Get() != sidebarWidth {
				t.Fatal("widening the window did not restore the sidebar")
			}
		})
	}
}

func TestSessionSidebarMotionKeepsRemoteCanvasStable(t *testing.T) {
	for _, titleNavigation := range []bool{false, true} {
		t.Run(fmt.Sprint(titleNavigation), func(t *testing.T) {
			s, h := toolbarHarness(t, 1)
			s.a.desktop, s.a.titleNavigation = true, titleNavigation
			now := time.Unix(1000, 0)
			h.frameAt(now)
			canvas := h.control(t, "Remote desktop canvas", semantic.Unknown)
			view, scale := s.screen.viewSize, s.screen.scale
			s.a.lib.toggleSessionSidebar()
			for _, elapsed := range []time.Duration{0, 50, 100, 150, 210} {
				h.frameAt(now.Add(elapsed * time.Millisecond))
				if after := h.control(t, "Remote desktop canvas", semantic.Unknown); after != canvas || view != s.screen.viewSize || scale != s.screen.scale {
					t.Fatal("sidebar animation changed the remote viewport or transform")
				}
				if elapsed == 100 {
					if extent := s.sidebarMotion.Get(); extent <= 0 || extent >= sessionSidebarWidth {
						t.Fatalf("session sidebar snapped instead of sliding: %v", extent)
					}
				}
			}
			if s.sidebarMotion.Animating() || hasSessionControl(h, "Sidebar reveal") {
				t.Fatal("session sidebar did not finish collapsing")
			}
			s.a.lib.toggleSessionSidebar()
			h.frameAt(now.Add(300 * time.Millisecond))
			h.frameAt(now.Add(400 * time.Millisecond))
			if extent := s.sidebarMotion.Get(); extent <= 0 || extent >= sessionSidebarWidth {
				t.Fatalf("session sidebar did not slide open: %v", extent)
			}
			h.frameAt(now.Add(510 * time.Millisecond))
			if s.sidebarMotion.Get() != sessionSidebarWidth || len(s.screen.input.(*recordedInput).q) != 0 {
				t.Fatal("opening sidebar failed or sent remote input")
			}
		})
	}
}

func TestSidebarMotionRespectsReducedMotionAndLeavesMobileImmediate(t *testing.T) {
	saved := theme.ReducedMotion
	t.Cleanup(func() { theme.ReducedMotion = saved })
	for _, desktop := range []bool{false, true} {
		a := testApp(t)
		a.desktop = desktop
		theme.ReducedMotion = desktop
		h := &appHarness{root: el.Root(a), size: image.Pt(1194, 834)}
		now := time.Unix(1000, 0)
		h.frameAt(now)
		a.lib.toggleSessionSidebar()
		h.frameAt(now)
		if a.lib.sidebarMotion.Get() != 0 || a.lib.sidebarMotion.Animating() {
			t.Fatalf("desktop=%v: sidebar animated despite reduced motion or mobile layout", desktop)
		}
	}
}
