package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

func TestMobileSessionChrome(t *testing.T) {
	for _, proto := range []string{connection.ProtocolSSH, connection.ProtocolVNC} {
		t.Run(proto, func(t *testing.T) {
			a := testApp(t)
			var s *sessionView
			if proto == connection.ProtocolSSH {
				s, _, _ = sshTabModel(t, a, "Build server", "build.example.com")
			} else {
				s = &sessionView{a: a, conn: connection.Profile{Name: "Build server", Host: "build.example.com", Proto: proto}, screen: touchScreen(), hideBar: true, barEdge: toolbarRight}
				s.screen.keyBarPinned = true
				a.sess = s
			}
			h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
			h.frame()
			if hasSessionControl(h, "Session navigation") {
				t.Fatal("mobile session should use unified floating chrome instead of a fixed header")
			}
			h.control(t, "Active session pill", semantic.Unknown)
			left := h.control(t, "Switch sessions", semantic.Button)
			settingsBtn := h.control(t, "Settings", semantic.Button)
			right := h.control(t, "Disconnect", semantic.Button)
			if left.Min.X != 12 || right.Max.X < 376 || right.Max.X > 380 || left.Min.Y != right.Min.Y || settingsBtn.Min.Y != right.Min.Y {
				t.Fatalf("corners: %v %v %v", left, settingsBtn, right)
			}
			h.click(t, "Settings", semantic.Button)
			if a.settings == nil {
				t.Fatal("settings did not open from session chrome")
			}
			a.closeSettings()
			h.frame()
			if proto == connection.ProtocolVNC {
				handle := h.control(t, "Show toolbar", semantic.Button)
				if handle.Min.X != 390-fabEdgeInset-fabSize || handle.Min.Y != 72 {
					t.Fatalf("default handle position: %v", handle)
				}
				tapToolbarControl(t, h, "Show toolbar")
				h.control(t, "Display settings", semantic.Button)
				if hasSessionControl(h, "Input mode") || hasSessionControl(h, "Help") {
					t.Fatal("removed Keys/Gestures buttons should not appear in simplified Control Center")
				}
				saveSnap := func(filename string) {
					if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
						if out, e := os.Create(filepath.Join(dir, filename)); e == nil {
							_ = png.Encode(out, snapshotHarness(t, h))
							out.Close()
						}
					}
				}
				saveSnap("cc-01-main.png")

				// Click Touch mode directly in Control Center
				h.click(t, "Touch mode", semantic.Button)
				if s.screen.mode != modeTouch {
					t.Fatal("clicking Touch mode did not switch pointer mode")
				}

				// Drill down into Display -> Back
				h.click(t, "Display settings", semantic.Button)
				h.control(t, "Display settings panel", semantic.Unknown)
				saveSnap("cc-02-display.png")
				h.click(t, "Back to controls", semantic.Button)

				// Drill down into Zoom -> Back
				h.click(t, "Zoom", semantic.Button)
				h.control(t, "Zoom panel", semantic.Unknown)
				saveSnap("cc-08-zoom.png")
				h.click(t, "Back to controls", semantic.Button)

				// Drill down into Info -> tapping static content inside card must NOT dismiss -> Pin HUD -> stays visible on outside tap
				h.click(t, "Show connection information", semantic.Button)
				infoRect := h.control(t, "Connection information", semantic.Unknown)
				saveSnap("cc-04-info.png")
				insideInfo := f32.Pt(float32(infoRect.Min.X+20), float32(infoRect.Min.Y+20))
				h.router.Queue(
					pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: insideInfo, Buttons: pointer.ButtonPrimary},
					pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: insideInfo},
				)
				h.frame()
				if !s.showInfo || !hasSessionControl(h, "Hide toolbar") {
					t.Fatal("tapping inside Connection Info card unexpectedly dismissed it")
				}
				// Pin HUD collapses Control Center and keeps live telemetry pinned even after tapping elsewhere
				tapBounds(h, revealControl(t, h, "Connection information", "Pin connection info", semantic.Button))
				if !s.infoPinned || hasSessionControl(h, "Hide toolbar") {
					t.Fatal("pinning connection info did not collapse toolbar and pin HUD")
				}
				h.control(t, "Pinned connection info", semantic.Unknown)
				saveSnap("cc-07-pinned-hud.png")
				outside := f32.Pt(195, 620)
				h.router.Queue(
					pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: outside, Buttons: pointer.ButtonPrimary},
					pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: outside},
				)
				h.frame()
				if !s.infoPinned || !hasSessionControl(h, "Pinned connection info") {
					t.Fatal("tapping outside dismissed pinned connection info HUD")
				}
				h.click(t, "Unpin connection info", semantic.Button)
				if s.infoPinned || hasSessionControl(h, "Pinned connection info") {
					t.Fatal("unpin button did not close pinned HUD")
				}

				// Verify redesigned Liquid Glass selection bubble renders cleanly
				s.screen.offerSelection(f32.Pt(100, 200), f32.Pt(260, 200))
				h.frame()
				h.control(t, "Selection actions", semantic.Unknown)
				saveSnap("cc-06-selection-bubble.png")
				s.screen.dismissSelection()
				h.frame()

				// VNC top chrome collapses cleanly into a minimal top-center handle and can be revealed on tap.
				s.hideDesktopTopBar()
				h.frame()
				if hasSessionControl(h, "Disconnect") {
					t.Fatal("expected VNC top bar to collapse when hidden")
				}
				h.click(t, "Show top controls", semantic.Button)
				h.control(t, "Disconnect", semantic.Button)
			} else {
				// SSH top chrome follows the same auto-hide / pull-down behavior as VNC.
				s.hideBar = true
				s.hideDesktopTopBar()
				h.frame()
				if hasSessionControl(h, "Disconnect") {
					t.Fatal("expected SSH top bar to collapse when hidden")
				}
				h.click(t, "Show top controls", semantic.Button)
				h.control(t, "Disconnect", semantic.Button)
			}
			if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
				f, err := os.Create(filepath.Join(dir, "mobile-"+proto+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err = png.Encode(f, snapshotHarness(t, h)); err != nil {
					t.Fatal(err)
				}
				for _, page := range []string{"Numbers", "Symbols", "Function keys"} {
					tapToolbarControl(t, h, page)
					out, e := os.Create(filepath.Join(dir, "mobile-"+proto+"-"+page+".png"))
					if e != nil {
						t.Fatal(e)
					}
					e = png.Encode(out, snapshotHarness(t, h))
					out.Close()
					if e != nil {
						t.Fatal(e)
					}
				}
			}
		})
	}
}

// Follow the same two-step navigation a user uses for less frequent keys.
func openDockMore(t *testing.T, h *appHarness) {
	t.Helper()
	if hasSessionControl(h, "Keyboard layer more") {
		return
	}
	tapToolbarControl(t, h, "More keys")
}
func prepareDockCategory(t *testing.T, h *appHarness, name string) bool {
	switch name {
	case "Numbers", "Symbols", "Function keys", "More keys":
	default:
		return false
	}
	if hasSessionControl(h, name) {
		return false
	}
	if !hasSessionControl(h, "Keyboard layer extra") && !hasSessionControl(h, "Choose key group") {
		h.click(t, "Keyboard extensions toggle", semantic.Button)
	}
	if hasSessionControl(h, "Choose key group") {
		h.click(t, "Choose key group", semantic.Button)
	}
	return false
}
func revealDockKey(t *testing.T, h *appHarness, name string) {
	t.Helper()
	switch name {
	case "Input source", "⌘", "Control", "Shift", "Alt":
		return
	}
	layer := "more"
	if name == "Paste" || name == "Enter" || name == "Backspace" || name == "Copy to phone" {
		layer = "extra"
	}
	if strings.HasPrefix(name, "F") {
		layer = "fn"
	}
	if len([]rune(name)) == 1 {
		ch := []rune(name)[0]
		if ch >= '0' && ch <= '9' {
			layer = "numbers"
		} else {
			layer = "symbols"
		}
	}
	row := h.control(t, "Keyboard layer "+layer, semantic.Unknown)
	viewport := h.size
	if viewport == (image.Point{}) {
		viewport = image.Pt(1194, 834)
	}
	for attempt := 0; attempt < 24; attempt++ {
		var bounds image.Rectangle
		var visit func(input.SemanticNode, image.Rectangle)
		visit = func(n input.SemanticNode, parent image.Rectangle) {
			if strings.HasPrefix(n.Desc.Label, "Keyboard layer ") {
				parent = n.Desc.Bounds
			}
			if n.Desc.Label == name && n.Desc.Class == semantic.Button && parent == row {
				bounds = n.Desc.Bounds
			}
			for _, c := range n.Children {
				visit(c, parent)
			}
		}
		for _, n := range h.router.AppendSemantics(nil) {
			visit(n, image.Rectangle{})
		}
		if !bounds.Empty() && bounds.In(row) && bounds.In(image.Rectangle{Max: viewport}) {
			return
		}
		dx := float32(140)
		if bounds.Empty() && attempt == 0 {
			// Fully clipped keys may be absent from the semantic tree. Start
			// from the left before searching a row that was already scrolled.
			dx = -10000
		} else if !bounds.Empty() && bounds.Min.X < row.Min.X {
			dx = -140
		}
		h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(float32(row.Min.X)+70*max(1, h.metric.PxPerDp), float32(row.Min.Y)+20*max(1, h.metric.PxPerDp)), Scroll: f32.Pt(dx, 0)})
		h.frame()
	}
	t.Fatalf("cannot reveal %s in dock", name)
}

func TestDesktopSessionSwitchBesideSidebar(t *testing.T) {
	for _, titlebar := range []bool{false, true} {
		s, h := toolbarHarness(t, 1)
		s.a.desktop = true
		s.sidebarCollapsed = true
		if titlebar {
			h.root = s.a.WindowContent()
			if !s.a.titleNavigation {
				continue
			}
		}
		h.frame()
		label := "Hide connections"
		if s.a.lib.sidebarCollapsed() {
			label = "Show connections"
		}
		sidebar := h.control(t, label, semantic.Button)
		if s.a.unifiedNavigation() {
			switcher := h.control(t, "Session switcher", semantic.Button)
			tabs := h.control(t, "Session tabs", semantic.Unknown)
			if switcher.Min.X < sidebar.Max.X || switcher.Min.X-sidebar.Max.X > 8 || tabs.Min.X < switcher.Max.X || tabs.Min.X-switcher.Max.X > 8 || hasSessionControl(h, "Switch sessions") {
				t.Fatalf("unexpected tab position: sidebar=%v switcher=%v tabs=%v", sidebar, switcher, tabs)
			}
			h.click(t, "New session", semantic.Button)
			if !s.a.sshNewTab {
				t.Fatal("session chooser did not open")
			}
			continue
		}
		switcher := h.control(t, "Switch sessions", semantic.Button)
		if switcher.Min.X < sidebar.Max.X || switcher.Min.X-sidebar.Max.X > 8 || switcher.Min.Y != sidebar.Min.Y {
			t.Fatalf("session switch is not beside sidebar: %v %v", sidebar, switcher)
		}
		h.click(t, "Switch sessions", semantic.Button)
		if !s.a.sessionPicker {
			t.Fatal("session switch did not open picker")
		}
	}
}

func TestCustomKeyboardAlwaysHasReachableCollapse(t *testing.T) {
	for _, layout := range [][]string{{"escape"}, {"collapse", "escape", "tab", "ctrl", "left", "right", "up", "down"}} {
		s, h := toolbarHarness(t, 1)
		prefs := s.a.store.Preferences()
		prefs.KeyboardCustom, prefs.KeyboardLayoutVersion, prefs.KeyboardKeys = true, 1, layout
		if err := s.a.store.SetPreferences(prefs); err != nil {
			t.Fatal(err)
		}
		s.screen.keyBarPinned = true
		s.keyboardCollapsed = false
		h.size = image.Pt(320, 640)
		h.frame()
		collapse := h.control(t, "Collapse key bar", semantic.Button)
		if !collapse.In(image.Rectangle{Max: h.size}) {
			t.Fatalf("collapse is clipped: %v", collapse)
		}
		h.click(t, "Collapse key bar", semantic.Button)
		if hasSessionControl(h, "Common keys") {
			t.Fatal("custom keyboard did not collapse")
		}
		h.click(t, "Keyboard", semantic.Button)
		if !hasSessionControl(h, "Common keys") {
			t.Fatal("custom keyboard did not reopen")
		}
	}
}

func TestMobileSessionTabsAlwaysHaveCloseButtons(t *testing.T) {
	a := testApp(t)
	sshSess, _, _ := sshTabModel(t, a, "Build", "build.example.com")
	vncSess := &sessionView{
		a:       a,
		conn:    connection.Profile{Name: "Studio", Host: "studio.local", Proto: connection.ProtocolVNC},
		screen:  touchScreen(),
		hideBar: true,
		barEdge: toolbarRight,
	}
	a.trackSession(vncSess)
	a.selectSession(sshSess)

	h := &appHarness{root: el.Root(a), size: image.Pt(834, 1194)}
	h.frame()

	// Both the active SSH tab and the inactive VNC tab must expose close buttons.
	sshClose := h.control(t, "Close SSH tab: 1 · Build", semantic.Button)
	vncClose := h.control(t, "Close Session tab: Studio", semantic.Button)
	if sshClose.Empty() || vncClose.Empty() {
		t.Fatalf("expected non-empty close buttons: ssh=%v vnc=%v", sshClose, vncClose)
	}
	if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
		if out, err := os.Create(filepath.Join(dir, "mobile-unified-tabs-ipad.png")); err == nil {
			_ = png.Encode(out, snapshotHarness(t, h))
			out.Close()
		}
	}

	// Closing the inactive VNC tab leaves only the single SSH tab, which still keeps its close button.
	h.click(t, "Close Session tab: Studio", semantic.Button)
	if len(a.allSessions()) != 1 || a.sess != sshSess {
		t.Fatalf("closing VNC tab left unexpected sessions: count=%d active=%v", len(a.allSessions()), a.sess)
	}
	h.control(t, "Close SSH tab: 1 · Build", semantic.Button)

	// Closing the last SSH tab exits cleanly to the library.
	h.click(t, "Close SSH tab: 1 · Build", semantic.Button)
	if a.sess != nil {
		t.Fatalf("closing last tab did not clear active session: %v", a.sess)
	}
}
