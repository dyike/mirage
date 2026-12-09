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

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

func TestToolPanelsShareCompactGeometry(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{390, 700}, {834, 834}} {
			for _, protocol := range []string{connection.ProtocolMac, connection.ProtocolRDP} {
				t.Run(fmt.Sprintf("%s/%v@%dx", protocol, size, density), func(t *testing.T) {
					s, h := toolbarHarness(t, density)
					h.size = size.Mul(density)
					s.conn.Proto, s.conn.Quality = protocol, connection.QualityAuto
					h.frame()
					for _, panel := range []struct {
						id, name string
						buttons  []string
					}{
						{"input", "Input mode panel", []string{"Ctrl+Space", "Shift"}},
						{"display", "Display settings panel", []string{"Auto", "Fast", "Lossless"}},
						{"zoom", "Zoom panel", []string{"Fit", "Fill", "Actual Size", "Zoom in", "Zoom out"}},
					} {
						s.panel = panel.id
						h.frame()
						bounds := h.control(t, panel.name, semantic.Unknown)
						if bounds.Dx() != 300*density || bounds.Dy() > 360*density || !bounds.In(image.Rectangle{Max: h.size}) {
							t.Fatalf("%s kept inconsistent panel sizing: %v", panel.name, bounds)
						}
						for _, name := range panel.buttons {
							if panel.id == "input" {
								// Additional shortcuts share the compact scrolling panel.
								revealInputSwitchControl(t, h, panel.name, name, semantic.Button)
							}
							if button := h.control(t, name, semantic.Button); button.Dy() != 36*density || !button.In(bounds) {
								t.Fatalf("%s kept an oversized or clipped option: %v", name, button)
							}
						}
						if panel.id == "display" && protocol == connection.ProtocolMac {
							// Video profiles are two-line cards, taller than the
							// single-line choices above them.
							option := h.control(t, "Video profile: Auto", semantic.Button)
							if option.Dy() < 44*density || option.Dy() > 56*density || !option.In(bounds) {
								t.Fatalf("two-line video option is oversized or clipped: %v", option)
							}
						}
					}
				})
			}
		}
	}
}

func tapToolbarControl(t *testing.T, h *appHarness, name string) {
	t.Helper()
	if prepareDockCategory(t, h, name) {
		return
	}
	bounds := h.control(t, name, semantic.Button)
	at := f32.Pt(float32(bounds.Min.X+bounds.Dx()/2), float32(bounds.Min.Y+bounds.Dy()/2))
	h.router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: at, Time: time.Second},
		pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: at, Time: time.Second + 20*time.Millisecond},
	)
	h.frame()
	h.settleSidebar(name)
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

func TestSessionInformationMovesAndCollapsesWithToolbar(t *testing.T) {
	for _, density := range []int{1, 2} {
		t.Run(fmt.Sprint(density), func(t *testing.T) {
			s, h := toolbarHarness(t, density)
			if hasSessionControl(h, "Connection information") {
				t.Fatal("connection details should start collapsed")
			}
			button := h.control(t, "Show connection information", semantic.Button)
			bar := h.control(t, "Session toolbar", semantic.Unknown)
			if !button.In(bar) || button.Size() != image.Pt(36, 36).Mul(density) || bar.Dx() != toolbarLength*density || bar.Dy() != 44*density {
				t.Fatalf("information is outside the compact toolbar: button=%v bar=%v", button, bar)
			}
			tapToolbarControl(t, h, "Show connection information")
			card := h.control(t, "Connection information", semantic.Unknown)
			if card.Overlaps(bar) || !s.showInfo {
				t.Fatalf("details obscure their toolbar: bar=%v card=%v", bar, card)
			}
			s.barPlaced, s.barEdge, s.barPosition = true, toolbarLeft, f32.Pt(38, 100)
			h.frame()
			moved := h.control(t, "Hide connection information", semantic.Button)
			bar = h.control(t, "Session toolbar", semantic.Unknown)
			if moved == button || !moved.In(bar) || h.control(t, "Connection information", semantic.Unknown) == card {
				t.Fatal("information did not follow the toolbar")
			}
			tapToolbarControl(t, h, "Hide toolbar")
			if !s.hideBar || s.showInfo || hasSessionControl(h, "Connection information") || hasSessionControl(h, "Show connection information") || hasSessionControl(h, "Hide connection information") {
				t.Fatal("collapsing toolbar left information covering the desktop")
			}
			tapToolbarControl(t, h, "Show toolbar")
			tapToolbarControl(t, h, "Show connection information")
			tapToolbarControl(t, h, "Hide connection information")
			if s.showInfo || hasSessionControl(h, "Connection information") {
				t.Fatal("information toggle cannot close the card")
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
		if hasSessionControl(h, "Show toolbar") {
			tapToolbarControl(t, h, "Show toolbar")
		}
		bar := h.control(t, "Session toolbar", semantic.Unknown)
		last := bar.Min.X
		for _, name := range []string{"Hide toolbar", "Show connection information", "Controls and gestures", "Input mode", "Display settings", "Zoom", "Refresh screen", "Disconnect"} {
			button := h.control(t, name, semantic.Button)
			if !button.In(bar) || button.Dx() != 36 || button.Dy() != 36 || button.Min.X < last {
				// Compact phone windows can scroll the bar horizontally, but
				// tablet windows must expose every action without scrolling.
				if size.X >= 600 || button.Dx() != 36 || button.Dy() != 36 {
					t.Fatalf("size=%v: misplaced or undersized %s: %v in %v", size, name, button, bar)
				}
			}
			last = button.Max.X
		}
		info := h.control(t, "Show connection information", semantic.Button)
		if !info.In(bar) || hasSessionControl(h, "Move toolbar by title") || hasSessionControl(h, "More options") {
			t.Fatalf("size=%v: obsolete title/menu or overlapping info", size)
		}
	}
}

func TestInformationAndToolPanelsDoNotStackWhileTyping(t *testing.T) {
	for _, textEvents := range []bool{false, true} {
		s, h := retentionHarness(t, 1)
		s.screen.textEvents = textEvents
		for _, panel := range []string{"Input mode", "Display settings", "Zoom"} {
			tapToolbarControl(t, h, "Show connection information")
			tapToolbarControl(t, h, panel)
			if s.showInfo || hasSessionControl(h, "Connection information") || s.panel == "" {
				t.Fatalf("%s stacked over connection information", panel)
			}
			assertRemoteKeyboardOpen(t, s, h)
			// Dismiss the popover through the remote canvas.
			for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
				h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(1050, 220)})
				h.frame()
			}
			assertRemoteKeyboardOpen(t, s, h)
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
			// Start on uncovered remote content. The expanded information
			// card intentionally handles gestures inside its own scroll area.
			if info && !hidden && image.Pt(100, 360).In(h.control(t, "Connection information", semantic.Unknown)) {
				t.Fatal("remote gesture starts inside information card")
			}
			for i, ev := range []pointer.Event{
				{Kind: pointer.Press, PointerID: 1, Position: f32.Pt(100, 360)},
				{Kind: pointer.Press, PointerID: 2, Position: f32.Pt(250, 360)},
				{Kind: pointer.Move, PointerID: 1, Position: f32.Pt(100, 480)},
				{Kind: pointer.Move, PointerID: 2, Position: f32.Pt(250, 480)},
				{Kind: pointer.Release, PointerID: 1, Position: f32.Pt(100, 480)},
				{Kind: pointer.Release, PointerID: 2, Position: f32.Pt(250, 480)},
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

// Exercise actual controls at iPad density with Omarchy's mixed-DPI layout.
func TestSelectedDisplayScalingControlsOnRetina(t *testing.T) {
	s, h := toolbarHarness(t, 2)
	s.conn.Proto = connection.ProtocolVNC
	s.screen.uiW, s.screen.uiH = 4320, 1350
	s.desktop = &rfb.DesktopLayout{Size: image.Pt(4320, 1350), Screens: []rfb.DesktopScreen{
		{ID: 0, Bounds: image.Rect(2400, 0, 4320, 1080)},
		{ID: 1, Bounds: image.Rect(0, 0, 2400, 1350)},
	}}
	s.hideBar = false
	for _, d := range s.desktop.Screens {
		s.displayID, s.displaySelected = d.ID, true
		s.applyDesktopSelection()
		s.panel = "zoom"
		h.frame()
		for _, option := range []struct {
			name string
			mode displayMode
		}{
			{"Fill", displayFill}, {"Actual Size", displayPixels}, {"Fit", displayFit},
		} {
			tapToolbarControl(t, h, option.name)
			w, h := float32(d.Bounds.Dx()), float32(d.Bounds.Dy())
			x, y := float32(s.screen.canvas.X)/w, float32(s.screen.canvas.Y)/h
			want := min(x, y)
			if option.mode == displayFill {
				want = max(x, y)
			}
			if option.mode == displayPixels {
				want = 1
			}
			if s.screen.viewMode != option.mode || s.screen.scale != want {
				t.Fatalf("display %d %s: mode=%v scale=%v want=%v", d.ID, option.name, s.screen.viewMode, s.screen.scale, want)
			}
			// Full-desktop coordinates must survive a nonzero selected origin.
			at := f32.Pt(float32(s.screen.viewSize.X)/2, float32(s.screen.viewSize.Y)/2)
			if p := s.screen.remotePoint(at); !p.In(d.Bounds) {
				t.Fatalf("display %d %s: input escaped selection: %v", d.ID, option.name, p)
			}
		}
	}
}
