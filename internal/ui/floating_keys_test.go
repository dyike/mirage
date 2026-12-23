package ui

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

func useFixedKeyBar(t *testing.T, a *App) {
	t.Helper()
	prefs := a.store.Preferences()
	prefs.KeyBarMode = "fixed"
	if err := a.store.SetPreferences(prefs); err != nil {
		t.Fatal(err)
	}
}

func TestFunctionKeysReserveCanvasSpaceAcrossRotation(t *testing.T) {
	for _, proto := range []string{connection.ProtocolSSH, connection.ProtocolVNC, connection.ProtocolRDP, connection.ProtocolMac} {
		for _, density := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s@%d", proto, density), func(t *testing.T) {
				a := testApp(t)
				useFixedKeyBar(t, a)
				var s *sessionView
				var terminal *terminalModel
				if proto == connection.ProtocolSSH {
					s, terminal, _ = sshTabModel(t, a, "Shell", "host")
					// Exercise the tint over a light canvas as well as the dark remote desktop.
					prefs := a.store.Preferences()
					prefs.TerminalTheme = "light"
					if err := a.store.SetPreferences(prefs); err != nil {
						t.Fatal(err)
					}
					terminal.engine.Write([]byte("Function keys over the terminal.\r\n"))
				} else {
					s = &sessionView{a: a, conn: connection.Profile{Proto: proto}, screen: touchScreen(), hideBar: true, barEdge: toolbarRight}
					s.screen.textEvents = true
					a.sess = s
				}
				s.keyboardCollapsed = true
				var adapted image.Point
				if proto == connection.ProtocolRDP || proto == connection.ProtocolMac {
					s.screen.onCanvas = func(size image.Point) { adapted = size }
				}
				h := &appHarness{root: a.WindowContent(), size: image.Pt(390, 844).Mul(density), metric: unit.Metric{PxPerDp: float32(density), PxPerSp: float32(density)}}
				h.frame()
				tapDockAcrossFrames(t, h, "Keyboard")
				tapDockAcrossFrames(t, h, "Hide keyboard")
				canvasName := "Remote desktop canvas"
				if terminal != nil {
					canvasName = "Terminal canvas"
				}
				for _, expanded := range []bool{false, true} {
					if expanded {
						tapToolbarControl(t, h, "Function keys")
					}
					for _, size := range []image.Point{{390, 844}, {844, 390}, {834, 1194}, {1194, 834}, {390, 844}} {
						h.size = size.Mul(density)
						h.frame()
						canvas := h.control(t, canvasName, semantic.Unknown)
						dock := h.control(t, "Keyboard extensions", semantic.Unknown)
						if canvas.Max.Y != dock.Min.Y || dock.Max != h.size || dock.Min.X != canvas.Min.X || dock.Max.X != canvas.Max.X {
							t.Fatalf("%v expanded=%v: dock %v must sit immediately below canvas %v", size, expanded, dock, canvas)
						}
						layers := 1
						if expanded {
							layers = 3
							if size.X > size.Y {
								layers = 2
							}
						}
						_, row := keyboardDockMetrics(float32(dock.Dx()) / float32(density))
						if dock.Dy() != layers*int(row)*density {
							t.Fatalf("wrong function key height: %v for %d rows", dock, layers)
						}
						for _, label := range []string{"Keyboard", "Collapse key bar", "Keyboard extensions toggle", "Escape"} {
							if bounds := h.control(t, label, semantic.Button); !bounds.In(dock) {
								t.Fatalf("%s is clipped in %v: %v in %v", label, size, bounds, dock)
							}
						}
						if terminal == nil {
							if s.screen.canvas != h.size || s.screen.viewSize != canvas.Size() || s.screen.keyboardFocusPadding != 0 {
								t.Fatalf("floating keys resized the remote image: canvas=%v view=%v bounds=%v", s.screen.canvas, s.screen.viewSize, canvas)
							}
							if s.screen.onCanvas != nil && adapted != h.size {
								t.Fatalf("adaptive resolution differs from the full canvas: %v != %v", adapted, canvas.Size())
							}
							bar := h.control(t, "Show toolbar", semantic.Button)
							if bar.Overlaps(dock) {
								t.Fatalf("toolbar covers function keys: bar=%v dock=%v", bar, dock)
							}
						} else if terminal.engine.Emulator.Width() != s.terminalView.columns || terminal.engine.Emulator.Height() != s.terminalView.rows {
							t.Fatal("terminal did not receive its new grid size")
						}
						if density == 1 && size.X < 900 && (proto == connection.ProtocolVNC || proto == connection.ProtocolSSH) {
							dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS")
							if dir != "" || size == image.Pt(390, 844) {
								pixels := snapshotHarness(t, h)
								for y := dock.Min.Y + int(row)/2; y < dock.Max.Y; y += int(row) {
									got := pixels.RGBAAt(dock.Min.X+1, y)
									surface := dockPalette(isSSHSession(s), a.store.PreferencesSnapshot()).surface
									if got.R != surface.R || got.G != surface.G || got.B != surface.B {
										t.Fatalf("dock surface at y=%d: got %v, want %v", y, got, surface)
									}
								}
								if dir == "" {
									continue
								}
								path := filepath.Join(dir, fmt.Sprintf("dock-%s-%dx%d-expanded%v.png", proto, size.X, size.Y, expanded))
								f, err := os.Create(path)
								if err != nil {
									t.Fatal(err)
								}
								err = png.Encode(f, pixels)
								f.Close()
								if err != nil {
									t.Fatal(err)
								}
							}
						}
					}
				}
				tapDockAcrossFrames(t, h, "Collapse key bar")
				if button := h.control(t, "Keyboard", semantic.Button); button.Max != image.Pt(h.size.X-fabEdgeInset*density, h.size.Y-keyboardFabBottom*density) || button.Dx() != fabSize*density {
					t.Fatalf("collapsed keyboard did not return to the right edge: %v", button)
				}
				if canvas := h.control(t, canvasName, semantic.Unknown); canvas.Max != h.size || hasSessionControl(h, "Common keys") {
					t.Fatalf("collapse did not restore the full canvas: %v", canvas)
				}
			})
		}
	}
}

func TestFloatingFunctionKeysStayFixedAndKeepGesturesLocal(t *testing.T) {
	a := testApp(t)
	s := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolRDP}, screen: touchScreen()}
	a.sess = s
	h := &appHarness{root: a.WindowContent(), size: image.Pt(1024, 768)}
	var resizes int
	s.screen.onCanvas = func(image.Point) { resizes++ }
	h.frame()
	before := h.control(t, "Keyboard extensions", semantic.Unknown)
	gap := before.Min.Add(image.Pt(keyGripWidth+1, before.Dy()/2))
	escape := h.control(t, "Escape", semantic.Button)
	remote := s.screen.input.(*recordedInput)
	remote.q = nil
	resizes = 0
	for _, start := range []image.Point{gap, escape.Min.Add(escape.Size().Div(2))} {
		end := start.Add(image.Pt(80, -120))
		for _, ev := range []pointer.Event{
			{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(float32(start.X), float32(start.Y))},
			{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Time: time.Second, Position: f32.Pt(float32(end.X), float32(end.Y))},
			{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Time: time.Second + time.Millisecond, Position: f32.Pt(float32(end.X), float32(end.Y))},
		} {
			h.router.Queue(ev)
			h.frame()
		}
		if after := h.control(t, "Keyboard extensions", semantic.Unknown); after != before {
			t.Fatalf("drag moved floating keys from %v to %v", before, after)
		}
	}
	h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(float32(gap.X), float32(gap.Y)), Scroll: f32.Pt(0, 24)})
	h.frame()
	if len(remote.q) > 0 {
		t.Fatalf("touching the floating keys sent unintended remote input: %+v", remote.q)
	}
	tapDockAcrossFrames(t, h, "Keyboard extensions toggle")
	tapDockAcrossFrames(t, h, "Collapse key bar")
	if resizes != 0 || s.screen.canvas != h.size {
		t.Fatalf("interacting with the floating keys resized the desktop: %d changes, %v", resizes, s.screen.canvas)
	}
}

func TestKeyBarInsetsAcrossWindowSizes(t *testing.T) {
	s, h := retentionHarness(t, 2)
	for _, size := range []image.Point{{844, 390}, {844, 145}, {1194, 834}, {1194, 430}, {834, 1194}, {834, 780}, {1024, 1366}, {1024, 910}, {390, 844}, {390, 330}} {
		h.size = size.Mul(2)
		h.frame()
		dock := h.control(t, "Keyboard extensions", semantic.Unknown)
		inset := int(keyBarInset) * 2 // 8dp at 2x
		if dock.Min.X != inset || dock.Max.X != h.size.X-inset {
			t.Fatalf("viewport %v: bar %v", size, dock)
		}
	}
	s.a.safeLeft, s.a.safeRight = 48, 32
	h.size = image.Pt(844, 390).Mul(2)
	h.frame()
	grip := h.control(t, "Move key bar", semantic.Unknown)
	if grip.Min.X < 96 {
		t.Fatalf("grip overlaps cutout: %v", grip)
	}
}

func TestPortraitTabletKeyBarKeepsWidthAndKeys(t *testing.T) {
	s, h := retentionHarness(t, 2)
	h.size = image.Pt(834, 1194).Mul(2)
	h.frame()
	check := func() {
		t.Helper()
		h.frame()
		dock := h.control(t, "Keyboard extensions", semantic.Unknown)
		inset := int(keyBarInset) * 2
		if dock.Min.X != inset || dock.Max.X != h.size.X-inset {
			t.Fatalf("unexpected tablet width: %v", dock)
		}
		for _, name := range []string{"Home", "Collapse key bar", "Keyboard extensions toggle"} {
			if key := h.control(t, name, semantic.Button); !key.In(dock) {
				t.Fatalf("%s outside bar: %v in %v", name, key, dock)
			}
		}
	}
	h.size.Y = 780 * 2
	check()
	tapDockAcrossFrames(t, h, "Hide keyboard")
	check()
	h.size.Y = 1194 * 2
	check()
	s.openSessionKeyboard()
	check()
}

func TestKeyBarDragPersistsAndDoesNotResizeRemote(t *testing.T) {
	s, h := retentionHarness(t, 2)
	// A full-width tablet bar can only move vertically, even on a diagonal drag.
	h.size = image.Pt(1024, 1366).Mul(2)
	h.frame()
	h.size.Y = 760 * 2
	h.frame()
	canvas := s.screen.canvas
	initial := h.control(t, "Keyboard extensions", semantic.Unknown)
	start := initial.Min.Add(image.Pt(32, initial.Dy()/2))
	send := func(kind pointer.Kind, x, y int) {
		p := start.Add(image.Pt(x, y))
		h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(float32(p.X), float32(p.Y))})
		h.frame()
	}
	send(pointer.Press, 0, 0)
	send(pointer.Move, 100, -60)
	send(pointer.Move, 200, -200)
	send(pointer.Release, 200, -200)
	moved := h.control(t, "Keyboard extensions", semantic.Unknown)
	if moved.Min != initial.Min.Add(image.Pt(0, -200)) {
		t.Fatalf("drag drift: %v -> %v", initial, moved)
	}
	if q := s.screen.input.(*recordedInput).q; len(q) > 0 {
		t.Fatalf("drag sent input: %+v", q)
	}
	assertRemoteKeyboardOpen(t, s, h)
	s.a.store = store.OpenAt(s.a.store.Directory())
	h.frame()
	if got := h.control(t, "Keyboard extensions", semantic.Unknown); got != moved {
		t.Fatalf("lost position %v -> %v", moved, got)
	}
	tapToolbarControl(t, h, "Keyboard extensions toggle")
	if got := h.control(t, "Keyboard extensions", semantic.Unknown); got.Max.Y != moved.Max.Y {
		t.Fatalf("bottom moved on expansion: %v -> %v", moved, got)
	}
	if s.screen.dockReserve != 0 || s.screen.canvas != canvas || s.screen.viewSize != h.size {
		t.Fatal("floating bar changed remote viewport")
	}
	for _, size := range []image.Point{{390, 844}, {844, 145}, {1024, 768}} {
		h.size = size.Mul(2)
		h.frame()
		dock := h.control(t, "Keyboard extensions", semantic.Unknown)
		if !dock.In(image.Rectangle{Max: h.size}) {
			t.Fatalf("offscreen %v in %v", dock, h.size)
		}
	}
}

func TestFloatingBarAvoidsTerminalCursor(t *testing.T) {
	a := testApp(t)
	s, m, _ := sshTabModel(t, a, "Shell", "host")
	h := &appHarness{root: a.WindowContent(), size: image.Pt(390, 650)}
	h.frame()
	rows := s.terminalView.rows
	m.engine.Write([]byte("\033[999;1H$ "))
	for _, expanded := range []bool{false, true} {
		s.showExtra, s.showNumbers = expanded, expanded
		h.frame()
		dock := h.control(t, "Keyboard extensions", semantic.Unknown)
		term := s.terminalView
		grid := h.control(t, "Terminal grid", semantic.Unknown)
		y := grid.Min.Y + (term.frame.Cursor.Y+1)*term.cellH
		if term.rows != rows || term.frame.Cursor.Y != rows-1 || dock.Max.Y != h.size.Y-8 || y > dock.Min.Y {
			t.Fatalf("rows %d/%d cursor %v at y=%d, dock %v", term.rows, rows, term.frame.Cursor, y, dock)
		}
	}
}

func TestKeyBarAutoHideOnlyAfterIMECloses(t *testing.T) {
	s, h := retentionHarness(t, 1)
	prefs := s.a.store.Preferences()
	prefs.KeyBarMode = "auto"
	if err := s.a.store.SetPreferences(prefs); err != nil {
		t.Fatal(err)
	}
	h.frame()
	h.frameAt(time.Now().Add(6 * time.Second))
	if !s.keyBarVisible() {
		t.Fatal("hid the active keyboard")
	}
	tapToolbarControl(t, h, "Hide keyboard")
	h.frameAt(time.Now().Add(6 * time.Second))
	if s.keyBarVisible() || !hasSessionControl(h, "Keyboard") {
		t.Fatal("did not collapse to launcher")
	}
}

func TestThirdKeyRowTracksDiagonalSwipe(t *testing.T) {
	for _, mode := range []string{"floating", "fixed"} {
		t.Run(mode, func(t *testing.T) {
			s, h := retentionHarness(t, 2)
			if mode == "fixed" {
				useFixedKeyBar(t, s.a)
			}
			s.showExtra, s.showSymbols = true, true
			h.size = image.Pt(390, 430).Mul(2)
			h.frame()
			remote := s.screen.input.(*recordedInput)
			remote.q = nil
			key := func() image.Rectangle { return h.control(t, "~", semantic.Button) }
			before := key()
			origin := before.Min.Add(before.Size().Div(2))
			for i, delta := range []image.Point{{}, {1, 5}, {-9, 6}, {-24, 7}, {-56, 9}, {-91, 11}, {-91, 11}} {
				kind := pointer.Move
				if i == 0 {
					kind = pointer.Press
				} else if i == 6 {
					kind = pointer.Release
				}
				p := origin.Add(delta.Mul(2))
				h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 3, Time: time.Duration(i*16) * time.Millisecond, Position: f32.Pt(float32(p.X), float32(p.Y))})
				h.frame()
				if i >= 3 && i < 6 {
					got := key()
					if got.Min.Y != before.Min.Y || before.Min.X-got.Min.X < (-delta.X-12)*2 {
						t.Fatalf("swipe %v did not track: %v -> %v", delta, before, got)
					}
				}
			}
			if len(remote.q) != 0 {
				t.Fatalf("swipe reached remote: %+v", remote.q)
			}
			assertRemoteKeyboardOpen(t, s, h)
		})
	}
}

func TestExpandedTabletDockUsesWindowOrientation(t *testing.T) {
	s, h := retentionHarness(t, 2)
	s.showExtra, s.showNumbers = true, true
	for _, size := range []image.Point{{834, 1194}, {834, 780}, {1194, 834}, {1194, 430}, {834, 1194}} {
		h.size = size.Mul(2)
		h.frame()
		dock := h.control(t, "Keyboard extensions", semantic.Unknown)
		picker := h.control(t, "Keyboard layer extra", semantic.Unknown)
		digits := h.control(t, "Keyboard layer numbers", semantic.Unknown)
		main := h.control(t, "Common keys", semantic.Unknown)
		if size.X == 1194 {
			if dock.Dy() != 2*main.Dy() || picker.Min.Y != digits.Min.Y || picker.Max.X > digits.Min.X || digits.Max.Y > main.Min.Y {
				t.Fatalf("landscape %v: picker %v digits %v main %v dock %v", size, picker, digits, main, dock)
			}
		} else if dock.Dy() != 3*main.Dy() || digits.Max.Y > picker.Min.Y || picker.Max.Y > main.Min.Y {
			t.Fatalf("portrait %v lost stacked rows: %v %v %v", size, digits, picker, main)
		}
	}
}

func TestAutoHideOverridesSavedPin(t *testing.T) {
	for _, proto := range []string{connection.ProtocolSSH, connection.ProtocolVNC, connection.ProtocolRDP, connection.ProtocolMac} {
		t.Run(proto, func(t *testing.T) {
			a := testApp(t)
			prefs := a.store.Preferences()
			prefs.KeyBarMode, prefs.KeyBarPinned = "auto", true
			if err := a.store.SetPreferences(prefs); err != nil {
				t.Fatal(err)
			}
			var s *sessionView
			if proto == connection.ProtocolSSH {
				s, _, _ = sshTabModel(t, a, "Shell", "host")
			} else {
				s = &sessionView{a: a, conn: connection.Profile{Proto: proto}, screen: touchScreen()}
				a.sess = s
			}
			s.screen.keyBarPinned = true
			s.openSessionKeyboard()
			h := &appHarness{root: a.WindowContent(), size: image.Pt(390, 844)}
			h.frame()
			tapDockAcrossFrames(t, h, "Hide keyboard")
			h.frame()
			now := time.Now()
			h.frameAt(now.Add(3 * time.Second))
			if !s.keyBarVisible() {
				t.Fatal("collapsed before the idle timeout")
			}
			h.frameAt(now.Add(5 * time.Second))
			if s.keyBarVisible() || !hasSessionControl(h, "Keyboard") {
				t.Fatalf("visible=%v float=%v pressed=%s", s.keyBarVisible(), s.functionKeysFloat(), s.dockPressedID)
			}
		})
	}
}
