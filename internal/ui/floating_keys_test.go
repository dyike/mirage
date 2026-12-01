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
)

func TestFunctionKeysFloatOverCanvasAcrossRotation(t *testing.T) {
	for _, proto := range []string{connection.ProtocolSSH, connection.ProtocolVNC, connection.ProtocolRDP, connection.ProtocolMac} {
		for _, density := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s@%d", proto, density), func(t *testing.T) {
				a := testApp(t)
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
						panel := h.control(t, "Floating function keys", semantic.Unknown)
						if !panel.In(canvas.Inset(keyPanelMargin*density-1)) || canvas.Max != h.size || dock.Empty() {
							t.Fatalf("%v expanded=%v: canvas=%v panel=%v dock=%v", size, expanded, canvas, panel, dock)
						}
						if panel != dock {
							t.Fatalf("extra space around floating keyboard rows: panel=%v rows=%v", panel, dock)
						}
						if gap := canvas.Max.Y - panel.Max.Y; gap != 12*density {
							t.Fatalf("%v expanded=%v: bottom gap = %d px, want 12 dp", size, expanded, gap)
						}
						layers := 1
						if expanded {
							layers = 3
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
							if s.screen.canvas != canvas.Size() || s.screen.viewSize != canvas.Size() || s.screen.keyboardInset != 0 {
								t.Fatalf("floating keys resized the remote image: canvas=%v view=%v bounds=%v", s.screen.canvas, s.screen.viewSize, canvas)
							}
							if s.screen.onCanvas != nil && adapted != canvas.Size() {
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
									outside := pixels.RGBAAt(dock.Min.X-2, y)
									got := pixels.RGBAAt(dock.Min.X+1, y)
									if got.R <= min(outside.R, colChromeHi.R) || got.R >= max(outside.R, colChromeHi.R) {
										t.Fatalf("expected translucent key background at y=%d: got %v, canvas %v, tint %v", y, got, outside, colChromeHi)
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
				if button := h.control(t, "Keyboard", semantic.Button); button.Max != h.size || button.Dx() != fabTuckedW*density {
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
	before := h.control(t, "Floating function keys", semantic.Unknown)
	gap := before.Min.Add(image.Pt(2, before.Dy()/2))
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
		if after := h.control(t, "Floating function keys", semantic.Unknown); after != before {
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
