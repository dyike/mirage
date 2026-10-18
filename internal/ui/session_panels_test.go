package ui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"

	"github.com/dyike/mirage/internal/rfb"
)

func tapToolbarControl(t *testing.T, h *appHarness, name string) {
	t.Helper()
	bounds := h.control(t, name, semantic.Button)
	at := f32.Pt(float32(bounds.Min.X+bounds.Dx()/2), float32(bounds.Min.Y+bounds.Dy()/2))
	h.router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: at, Time: time.Second},
		pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: at, Time: time.Second + 20*time.Millisecond},
	)
	h.frame()
}

func hasSessionControl(h *appHarness, name string) bool {
	var visit func(input.SemanticNode) bool
	visit = func(node input.SemanticNode) bool {
		if node.Desc.Description == "el-inert" {
			return false
		}
		if node.Desc.Label == name {
			return true
		}
		for _, child := range node.Children {
			if visit(child) {
				return true
			}
		}
		return false
	}
	for _, node := range h.router.AppendSemantics(nil) {
		if visit(node) {
			return true
		}
	}
	return false
}

func TestSessionInfoIsTopLeftAndIndependentOfToolbar(t *testing.T) {
	for _, density := range []int{1, 2} {
		t.Run(fmt.Sprint(density), func(t *testing.T) {
			s, h := toolbarHarness(t, density)
			if hasSessionControl(h, "Connection information") {
				t.Fatal("connection details should start collapsed")
			}
			button := h.control(t, "Show connection information", semantic.Button)
			if button != image.Rect(12*density, 12*density, 60*density, 60*density) {
				t.Fatalf("information button is not top-left: %v", button)
			}
			bar := h.control(t, "Session toolbar", semantic.Unknown)
			if button.Overlaps(bar) || bar.Dx() != 332*density {
				t.Fatalf("toolbar overlaps information or retains the old title: button=%v bar=%v", button, bar)
			}
			tapToolbarControl(t, h, "Show connection information")
			card := h.control(t, "Connection information", semantic.Unknown)
			if card.Min.X != button.Min.X || card.Min.Y < button.Max.Y || !s.showInfo {
				t.Fatalf("details did not expand below the button: button=%v card=%v", button, card)
			}
			tapToolbarControl(t, h, "Hide toolbar")
			if !s.hideBar || !s.showInfo || h.control(t, "Connection information", semantic.Unknown) != card {
				t.Fatal("hiding toolbar also hid or moved connection details")
			}
			tapToolbarControl(t, h, "Hide connection information")
			if s.showInfo || hasSessionControl(h, "Connection information") || !s.hideBar {
				t.Fatal("collapsing information changed the hidden toolbar")
			}
			tapToolbarControl(t, h, "Show toolbar")
			if after := h.control(t, "Session toolbar", semantic.Unknown); after != bar {
				t.Fatalf("toolbar restore changed its position: %v != %v", after, bar)
			}
			if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
				t.Fatalf("information controls sent remote input: %+v", q)
			}
		})
	}
}

func TestToolbarActionsHaveRequestedOrderAndTouchTargets(t *testing.T) {
	for _, size := range []image.Point{{1194, 834}, {834, 1194}, {600, 400}, {390, 600}} {
		_, h := toolbarHarness(t, 1)
		h.size = size
		h.frame()
		bar := h.control(t, "Session toolbar", semantic.Unknown)
		last := bar.Min.X
		for _, name := range []string{"Input mode", "Display settings", "Zoom", "Refresh screen", "Disconnect", "Hide toolbar"} {
			button := h.control(t, name, semantic.Button)
			if !button.In(bar) || button.Dx() < 44 || button.Dy() < 44 || button.Min.X < last {
				// Compact phone windows can scroll the bar horizontally, but
				// tablet windows must expose every action without scrolling.
				if size.X >= 600 || button.Dx() < 44 || button.Dy() < 44 {
					t.Fatalf("size=%v: misplaced or undersized %s: %v in %v", size, name, button, bar)
				}
			}
			last = button.Max.X
		}
		info := h.control(t, "Show connection information", semantic.Button)
		if info.Overlaps(bar) || hasSessionControl(h, "Move toolbar by title") || hasSessionControl(h, "More options") {
			t.Fatalf("size=%v: obsolete title/menu or overlapping info", size)
		}
	}
}

func TestInputModePanelSwitchesWithoutRemoteClicks(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	for _, option := range []struct {
		name string
		mode pointerMode
	}{{"Touch mode", modeTouch}, {"Trackpad mode", modeTrackpad}} {
		tapToolbarControl(t, h, "Input mode")
		h.control(t, "Touch mode", semantic.Button)
		h.control(t, "Trackpad mode", semantic.Button)
		tapToolbarControl(t, h, option.name)
		if s.screen.mode != option.mode || s.panel != "" || hasSessionControl(h, "Touch mode") {
			t.Fatalf("input selection failed: mode=%v panel=%q", s.screen.mode, s.panel)
		}
	}
	if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
		t.Fatalf("selecting input mode sent remote clicks: %+v", q)
	}
}

func TestZoomControlsAreSeparateFromDisplaySettings(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	tapToolbarControl(t, h, "Display settings")
	if hasSessionControl(h, "Actual Size") {
		t.Fatal("scaling still lives in display settings")
	}
	// Dismiss the panel before selecting its neighbouring toolbar action.
	s.panel = ""
	h.frame()
	tapToolbarControl(t, h, "Zoom")
	if s.panel != "zoom" || hasSessionControl(h, "Lossless") {
		t.Fatal("zoom includes quality or did not open")
	}
	tapToolbarControl(t, h, "Zoom in")
	if s.screen.zoom != 1.25 {
		t.Fatalf("zoom in: %v", s.screen.zoom)
	}
	tapToolbarControl(t, h, "Reset zoom")
	if s.screen.zoom != 1 {
		t.Fatalf("reset zoom: %v", s.screen.zoom)
	}
	tapToolbarControl(t, h, "Actual Size")
	if s.screen.viewMode != displayPixels || s.screen.scale != 1 {
		t.Fatalf("actual size: mode=%v scale=%v", s.screen.viewMode, s.screen.scale)
	}
	tapToolbarControl(t, h, "Fit")
	for range 8 {
		if s.screen.zoom > 0.5 {
			tapToolbarControl(t, h, "Zoom out")
		}
	}
	if s.screen.viewMode != displayFit || s.screen.zoom != 0.5 {
		t.Fatalf("zoom out limit: mode=%v zoom=%v", s.screen.viewMode, s.screen.zoom)
	}
	for range 20 {
		if s.screen.zoom < 4 {
			tapToolbarControl(t, h, "Zoom in")
		}
	}
	if s.screen.zoom != 4 {
		t.Fatalf("zoom in limit: %v", s.screen.zoom)
	}
	if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
		t.Fatalf("zooming sent remote input: %+v", q)
	}
}

func TestInfoAndRefreshPreserveKeyboardFocusAndDisconnectRemainsDirect(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.screen.textEvents, s.screen.keyboardPanning = true, true
	tapToolbarControl(t, h, "Keyboard")
	h.size.Y = 430
	h.frame()
	for _, name := range []string{"Show connection information", "Hide connection information", "Refresh screen"} {
		tapToolbarControl(t, h, name)
		if !s.screen.keyboard || !h.router.Source().Focused(s.screen) {
			t.Fatalf("%s stole keyboard focus", name)
		}
	}
	if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
		t.Fatalf("local controls sent remote clicks: %+v", q)
	}
	h.router.Queue(key.EditEvent{Text: "abc123"})
	h.frame()
	if q := s.screen.input.(*recordedInput).q; len(q) != 12 {
		t.Fatalf("local controls lost keyboard input: %+v", q)
	}
	tapToolbarControl(t, h, "Disconnect")
	if s.a.sess != nil {
		t.Fatal("close action did not disconnect")
	}
}

func TestSessionChromeDoesNotInterceptRemoteTwoFingerScroll(t *testing.T) {
	for _, info := range []bool{false, true} {
		for _, hidden := range []bool{false, true} {
			s, h := toolbarHarness(t, 1)
			s.showInfo, s.hideBar = info, hidden
			s.screen.setMode(modeTrackpad)
			h.frame()
			for i, ev := range []pointer.Event{
				{Kind: pointer.Press, PointerID: 1, Position: f32.Pt(700, 320)},
				{Kind: pointer.Press, PointerID: 2, Position: f32.Pt(850, 320)},
				{Kind: pointer.Move, PointerID: 1, Position: f32.Pt(700, 440)},
				{Kind: pointer.Move, PointerID: 2, Position: f32.Pt(850, 440)},
				{Kind: pointer.Release, PointerID: 1, Position: f32.Pt(700, 440)},
				{Kind: pointer.Release, PointerID: 2, Position: f32.Pt(850, 440)},
			} {
				ev.Source, ev.Time = pointer.Touch, time.Second+time.Duration(i)*20*time.Millisecond
				h.router.Queue(ev)
				h.frame()
			}
			wheels := 0
			for _, ev := range s.screen.input.(*recordedInput).q {
				if ev.buttons&rfb.ButtonWheelUp != 0 {
					wheels++
				}
				if ev.buttons&(rfb.ButtonLeft|rfb.ButtonRight) != 0 {
					t.Fatalf("info=%v hidden=%v: scrolling sent a click: %+v", info, hidden, ev)
				}
			}
			if wheels == 0 {
				t.Fatalf("info=%v hidden=%v: session chrome swallowed remote scrolling", info, hidden)
			}
		}
	}
}
