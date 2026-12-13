package ui

import (
	"fmt"
	"image"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
)

func TestTitleSessionGeometryFitsNormalButtonsOnBothPlatforms(t *testing.T) {
	for _, platform := range []string{"darwin", "windows"} {
		for _, width := range []float32{600, 699, 700, 760, 834, 999, 1000, 1194, 1280} {
			t.Run(fmt.Sprintf("%s/%g", platform, width), func(t *testing.T) {
				for _, expanded := range []bool{false, true} {
					l := titleSessionGeometryForPlatform(width, expanded, platform)
					if l.size < 30 || l.gap < 4 || l.nameWidth < 64 {
						t.Fatalf("buttons or name were squeezed: %+v", l)
					}
					native := float32(162)
					if platform == "darwin" {
						native = 12
					}
					right := native + 2*l.size + l.gap
					if expanded {
						right += l.gap + l.toolsWidth
						count := l.visibleTools
						if l.overflow {
							count++
						}
						if l.toolsWidth != float32(count)*(l.size+l.gap)-l.gap {
							t.Fatalf("tools do not fit their allotted space: %+v", l)
						}
					}
					if nameRight := (width + l.nameWidth) / 2; nameRight+8 > width-right {
						t.Fatalf("toolbar overlaps centered name: %+v", l)
					}
				}
			})
		}
	}
}

func TestTitleSessionOverflowKeepsEveryActionReachable(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	s.hideBar, s.sidebarCollapsed = false, true
	h.root = s.a.WindowContent()
	if !s.a.titleNavigation {
		t.Skip("platform does not use a unified titlebar")
	}
	h.size = image.Pt(600, 600)
	h.frame()
	canvas := h.control(t, "Remote desktop canvas", semantic.Unknown)
	if s.a.unifiedNavigation() {
		h.click(t, "Session tools", semantic.Button)
		for _, label := range []string{"Display settings", "Special keys", "Input", "Refresh screen", "Show connection information", "Desktop controls"} {
			h.control(t, label, semantic.Button)
		}
		h.click(t, "Desktop controls", semantic.Button)
		if !s.showHelp {
			t.Fatal("help did not open")
		}
		h.click(t, "Session tools", semantic.Button)
		if s.showHelp || hasSessionControl(h, "Session controls") {
			t.Fatal("tools did not close")
		}
	} else {
		more := h.control(t, "More tools", semantic.Button)
		if more.Dx() != 30 {
			t.Fatalf("overflow button was squeezed: %v", more)
		}
		h.click(t, "More tools", semantic.Button)
		popup := h.control(t, "Desktop tools popup", semantic.Unknown)
		for _, action := range s.titleSessionActions() {
			bounds := h.control(t, action.label, semantic.Button)
			if bounds.Min.Y >= 39 && !bounds.In(popup) {
				t.Fatalf("overflow action is clipped: %s %v", action.label, bounds)
			}
		}
		h.click(t, "Desktop controls", semantic.Button)
		if !s.showHelp || s.panel != "" || hasSessionControl(h, "More session tools") {
			t.Fatal("overflow action did not replace menu with help")
		}
		h.click(t, "Collapse menu", semantic.Button)
		if hasSessionControl(h, "Desktop tools popup") || !s.hideBar {
			t.Fatal("collapse did not dismiss tools")
		}
	}
	if after := h.control(t, "Remote desktop canvas", semantic.Unknown); after.Dy() < canvas.Dy() {
		t.Fatal("overflow shrank the remote canvas size")
	}
	if len(s.screen.input.(*recordedInput).q) != 0 {
		t.Fatal("overflow clicks reached the remote desktop")
	}
}
