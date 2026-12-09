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
				if handle.Min.X != 346 || handle.Min.Y != 72 {
					t.Fatalf("default handle position: %v", handle)
				}
				tapToolbarControl(t, h, "Show toolbar")
				h.control(t, "Input mode", semantic.Button)
				tapToolbarControl(t, h, "Hide toolbar")

				// VNC top chrome collapses cleanly into a minimal top-center handle and can be revealed on tap.
				s.hideDesktopTopBar()
				h.frame()
				if hasSessionControl(h, "Disconnect") {
					t.Fatal("expected VNC top bar to collapse when hidden")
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
	if !hasSessionControl(h, "Keyboard layer extra") {
		h.click(t, "Keyboard extensions toggle", semantic.Button)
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
