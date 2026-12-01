package ui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
)

func TestToolbarStartsCollapsedAtUpperRight(t *testing.T) {
	for _, density := range []int{1, 2} {
		s, h := toolbarHarness(t, density)
		s.hideBar, s.barEdge = true, toolbarRight
		h.frame()
		button := h.control(t, "Show toolbar", semantic.Button)
		if want := image.Rect(1150*density, 72*density, 1194*density, 116*density); button != want || hasSessionControl(h, "Session toolbar") {
			t.Fatalf("collapsed toolbar not at upper right: got=%v want=%v", button, want)
		}
		tapToolbarControl(t, h, "Show toolbar")
		bar := h.control(t, "Session toolbar", semantic.Unknown)
		if bar.Dx() != 44*density || bar.Dy() != toolbarLength*density || bar.Max.X != 1194*density {
			t.Fatalf("right toolbar did not expand vertically: %v", bar)
		}
		tapToolbarControl(t, h, "Hide toolbar")
		if after := h.control(t, "Show toolbar", semantic.Button); after != button {
			t.Fatalf("collapse moved the corner button: %v", after)
		}
	}
}

func TestToolbarAllEdgesExposeEveryActionWithoutScrolling(t *testing.T) {
	for _, edge := range []toolbarEdge{toolbarTop, toolbarRight, toolbarBottom, toolbarLeft} {
		for _, size := range []image.Point{{1194, 834}, {834, 1194}, {390, 600}, {600, 280}} {
			t.Run(fmt.Sprintf("%v/%v", edge, size), func(t *testing.T) {
				s, h := toolbarHarness(t, 1)
				h.size, s.barEdge = size, edge
				s.screen.keyboard, s.showFn = size.Y < 400, size.Y < 400
				s.keyboardCollapsed = !s.screen.keyboard
				h.frame()
				if hasSessionControl(h, "Show toolbar") {
					tapToolbarControl(t, h, "Show toolbar")
				}
				bar := h.control(t, "Session toolbar", semantic.Unknown)
				bottom := size.Y - 12
				if s.screen.keyboard {
					bottom -= int(s.keyBarHeight())
				} else {
					bottom -= 60
				}
				if !bar.In(image.Rect(0, 12, size.X, bottom)) {
					t.Fatalf("toolbar outside unobscured viewport: %v", bar)
				}
				for _, label := range []string{"Controls and gestures", "Input mode", "Display settings", "Zoom", "Refresh screen", "Disconnect", "Hide toolbar"} {
					button := h.control(t, label, semantic.Button)
					if !button.In(bar) || button.Dx() != 36 || button.Dy() != 36 {
						t.Fatalf("%s requires scrolling or is undersized: %v in %v", label, button, bar)
					}
				}
				if !h.control(t, "Show connection information", semantic.Button).In(bar) {
					t.Fatal("information button is outside the toolbar")
				}
				if size.X >= 834 && size.Y >= 834 {
					vertical := edge == toolbarLeft || edge == toolbarRight
					if vertical && bar.Dx() >= bar.Dy() || !vertical && bar.Dy() >= bar.Dx() {
						t.Fatalf("wrong edge orientation: %v", bar)
					}
				}
				// Vertical edge popovers open inward, not off the display.
				tapToolbarControl(t, h, "Input mode")
				if panel := h.control(t, "Input mode panel", semantic.Unknown); !panel.In(image.Rectangle{Max: size}) {
					t.Fatalf("input popover escaped viewport: %v", panel)
				}
				if size.Y >= 400 {
					for _, label := range []string{"Touch mode", "Trackpad mode"} {
						if button := h.control(t, label, semantic.Button); !button.In(image.Rectangle{Max: size}) {
							t.Fatalf("%s popover escaped viewport: %v", label, button)
						}
					}
				}
			})
		}
	}
}

func TestToolbarDragToEachEdgeChangesOrientation(t *testing.T) {
	for _, drop := range []struct {
		edge toolbarEdge
		at   f32.Point
	}{
		{toolbarLeft, f32.Pt(34, 330)}, {toolbarRight, f32.Pt(1160, 330)}, {toolbarTop, f32.Pt(600, 34)}, {toolbarBottom, f32.Pt(600, 740)},
	} {
		t.Run(fmt.Sprint(drop.edge), func(t *testing.T) {
			s, h := toolbarHarness(t, 1)
			grip := h.control(t, "Hide toolbar", semantic.Button)
			at := f32.Pt(float32(grip.Min.X+22), float32(grip.Min.Y+22))
			for _, ev := range []pointer.Event{
				{Kind: pointer.Press, Position: at}, {Kind: pointer.Move, Position: drop.at}, {Kind: pointer.Release, Position: drop.at},
			} {
				ev.Source, ev.PointerID, ev.Time = pointer.Touch, 1, time.Second
				h.router.Queue(ev)
				h.frame()
			}
			if s.barEdge != drop.edge || s.barDrag.active {
				t.Fatalf("wrong dock after drop: got=%v want=%v", s.barEdge, drop.edge)
			}
			bar := h.control(t, "Session toolbar", semantic.Unknown)
			if vertical := drop.edge == toolbarLeft || drop.edge == toolbarRight; vertical && bar.Dx() >= bar.Dy() || !vertical && bar.Dy() >= bar.Dx() {
				t.Fatalf("wrong docked shape: %v", bar)
			}
			if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
				t.Fatalf("docking sent remote input: %+v", q)
			}
		})
	}
}
