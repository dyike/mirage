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
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// Locate a marker in the rendered picture, then click that actual pixel.
// This checks rendering and routed input together, including letterboxing
// and Windows display densities, rather than comparing two inverse helpers.
func TestMouseClicksRenderedPictureAtWindowsDensities(t *testing.T) {
	for _, dpi := range []float32{1, 1.25, 1.5, 2} {
		for _, mode := range []displayMode{displayFit, displayFill, displayPixels} {
			t.Run(fmt.Sprintf("dpi=%v/mode=%d", dpi, mode), func(t *testing.T) {
				s, h := mouseHarness(t)
				h.metric = unit.Metric{PxPerDp: dpi, PxPerSp: dpi}
				s.viewMode = mode
				fb := &frame.Framebuffer{W: 1920, H: 1080, Pix: make([]byte, 1920*1080*4)}
				for y := 690; y < 710; y++ {
					for x := 1390; x < 1410; x++ {
						i := (y*fb.W + x) * 4
						copy(fb.Pix[i:i+4], []byte{255, 0, 255, 255})
					}
				}
				s.commit(fb, nil)
				s.drain()
				h.frame()
				pixels := snapshotHarness(t, h)
				var marker image.Rectangle
				for y := 0; y < pixels.Bounds().Max.Y; y++ {
					for x := 0; x < pixels.Bounds().Max.X; x++ {
						c := pixels.RGBAAt(x, y)
						if c.R > 240 && c.G < 15 && c.B > 240 {
							marker = marker.Union(image.Rect(x, y, x+1, y+1))
						}
					}
				}
				if marker.Empty() {
					t.Fatal("rendered target is missing")
				}
				at := marker.Min.Add(marker.Max).Div(2)
				s.input.(*recordedInput).q = nil
				h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(float32(at.X), float32(at.Y)), Buttons: pointer.ButtonPrimary})
				h.frame()
				q := s.input.(*recordedInput).q
				if len(q) == 0 || !q[len(q)-1].pos.In(image.Rect(1390, 690, 1410, 710)) {
					t.Fatalf("click at rendered target %v missed the remote target: %+v", at, q)
				}
			})
		}
	}
}

func mouseHarness(t *testing.T) (*screen, *appHarness) {
	t.Helper()
	a := testApp(t)
	screen := touchScreen()
	screen.clipboard = false
	a.sess = &sessionView{a: a, hideBar: true, conn: connection.Profile{Name: "Terminal", Proto: connection.ProtocolVNC}, screen: screen, size: image.Pt(1024, 768), rateAt: time.Now(), keyboardCollapsed: true}
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	return screen, harness
}

func TestMouseClickKeepsRemoteKeyboardFocus(t *testing.T) {
	screen, harness := mouseHarness(t)
	position := f32.Pt(400, 400)
	harness.router.Queue(
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: position},
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: position, Buttons: pointer.ButtonPrimary},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: position},
	)
	harness.frame()
	if !harness.router.Source().Focused(screen) {
		t.Fatal("clicking the remote screen did not retain keyboard focus")
	}
	screen.input.(*recordedInput).q = nil
	harness.router.Queue(
		key.Event{Name: key.NameCtrl, State: key.Press, Modifiers: key.ModCtrl},
		key.Event{Name: "B", State: key.Press, Modifiers: key.ModCtrl},
		key.Event{Name: "B", State: key.Release, Modifiers: key.ModCtrl},
		key.Event{Name: key.NameCtrl, State: key.Release},
		key.Event{Name: key.NameRightArrow, State: key.Press},
		key.Event{Name: key.NameRightArrow, State: key.Release},
	)
	harness.frame()
	events := screen.input.(*recordedInput).q
	if len(events) != 6 || events[0].sym != rfb.XKControlL || events[1].sym != 'b' || events[4].sym != rfb.XKRight {
		t.Fatalf("tmux prefix and resize keys were not forwarded: %+v", events)
	}
}

func TestMobileMouseClickActivatesNativeTextWithoutKeyDock(t *testing.T) {
	s, h := mouseHarness(t)
	s.textEvents = true // iPad's committed-text path, even with a physical keyboard
	for click := range 2 {
		for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
			buttons := pointer.Buttons(0)
			if kind == pointer.Press {
				buttons = pointer.ButtonPrimary
			}
			h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: buttons})
			h.frame()
			if kind == pointer.Press && h.router.TextInputState() != input.TextInputOpen {
				t.Fatalf("click %d focused only the router, not UIKit's text responder", click)
			}
		}
		if !h.router.Source().Focused(s) || s.keyboard {
			t.Fatal("physical mouse failed to focus text independently of the on-screen key dock")
		}
		s.input.(*recordedInput).q = nil
		h.router.Queue(key.EditEvent{Text: "a中"})
		h.frame()
		q := s.input.(*recordedInput).q
		if len(q) != 4 || q[0].sym != 'a' || !q[0].down || q[1].down || q[2].sym != rfb.RuneKeysym('中') || !q[2].down || q[3].down {
			t.Fatalf("native Latin/Chinese text did not reach the remote once: %+v", q)
		}
	}
}

func TestDesktopMouseClickDoesNotActivateSoftwareText(t *testing.T) {
	s, h := mouseHarness(t)
	s.textEvents = false
	h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: pointer.ButtonPrimary})
	h.frame()
	if h.router.TextInputState() == input.TextInputOpen {
		t.Fatal("desktop raw keyboard path opened the software text responder")
	}
}

func TestMouseCancelReleasesRemoteButton(t *testing.T) {
	screen, harness := mouseHarness(t)
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: pointer.ButtonPrimary})
	harness.frame()
	harness.router.Queue(pointer.Event{Kind: pointer.Cancel, Source: pointer.Mouse})
	harness.frame()
	events := screen.input.(*recordedInput).q
	if len(events) == 0 || events[len(events)-1].buttons != 0 || screen.buttons != 0 {
		t.Fatalf("canceled drag left the remote button down: %+v", events)
	}
}

func TestMouseDragPreservesButtonAcrossFrames(t *testing.T) {
	screen, harness := mouseHarness(t)
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: pointer.ButtonPrimary})
	harness.frame()
	screen.input.(*recordedInput).q = nil
	harness.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(450, 400), Buttons: pointer.ButtonPrimary})
	harness.frame()
	events := screen.input.(*recordedInput).q
	if len(events) != 1 || events[0].buttons != rfb.ButtonLeft || !events[0].move {
		t.Fatalf("drag did not hold the remote button: %+v", events)
	}
	harness.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(450, 400)})
	harness.frame()
	events = screen.input.(*recordedInput).q
	if len(events) != 2 || events[1].buttons != 0 {
		t.Fatalf("drag did not release the remote button: %+v", events)
	}
}

func TestMousePressPreservesHeldModifier(t *testing.T) {
	screen, harness := mouseHarness(t)
	position := f32.Pt(400, 400)
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: position, Buttons: pointer.ButtonPrimary}, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: position})
	harness.frame()
	harness.router.Queue(key.Event{Name: key.NameCtrl, State: key.Press, Modifiers: key.ModCtrl})
	harness.frame()
	screen.input.(*recordedInput).q = nil
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: position, Buttons: pointer.ButtonPrimary, Modifiers: key.ModCtrl})
	harness.frame()
	for _, event := range screen.input.(*recordedInput).q {
		if event.isKey && event.sym == rfb.XKControlL && !event.down {
			t.Fatal("clicking the remote screen released a held modifier")
		}
	}
}

func TestMouseFocusLossReleasesButtonsAndKeys(t *testing.T) {
	screen, harness := mouseHarness(t)
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: pointer.ButtonPrimary})
	harness.frame()
	harness.router.Queue(key.Event{Name: key.NameCtrl, State: key.Press, Modifiers: key.ModCtrl})
	harness.frame()
	screen.input.(*recordedInput).q = nil
	harness.router.Queue(key.FocusEvent{Focus: false})
	harness.frame()
	events := screen.input.(*recordedInput).q
	if len(events) != 2 || events[0].buttons != 0 || !events[1].isKey || events[1].sym != rfb.XKControlL || events[1].down || screen.buttons != 0 {
		t.Fatalf("real focus loss did not release the remote input state: %+v", events)
	}
}

func TestMouseDragAcrossToolbarRetainsCapture(t *testing.T) {
	screen, harness := mouseHarness(t)
	harness.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: f32.Pt(400, 400), Buttons: pointer.ButtonPrimary})
	harness.frame()
	screen.input.(*recordedInput).q = nil
	harness.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(680, 35), Buttons: pointer.ButtonPrimary})
	harness.frame()
	harness.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(1250, 35), Buttons: pointer.ButtonPrimary})
	harness.frame()
	harness.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(1250, 35)})
	harness.frame()
	events := screen.input.(*recordedInput).q
	if len(events) != 3 || events[0].buttons != rfb.ButtonLeft || events[1].buttons != rfb.ButtonLeft || events[2].buttons != 0 {
		t.Fatalf("drag lost capture over toolbar or beyond window: %+v", events)
	}
	if !harness.router.Source().Focused(screen) {
		t.Fatal("drag transferred keyboard focus to the toolbar")
	}
}

func TestMouseSelectionPansPastVisibleRowsAndStopsOnRelease(t *testing.T) {
	s, h := mouseHarness(t)
	s.uiW, s.uiH, s.viewMode = 2048, 1536, displayPixels
	h.frame()
	position := f32.Pt(600, 820)
	before := s.origin
	h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: position, Buttons: pointer.ButtonPrimary})
	h.frame()
	s.input.(*recordedInput).q = nil
	h.frame() // no new motion: keep dragging while revealing the hidden rows
	if s.origin.Y >= before.Y {
		t.Fatal("mouse selection stopped at the visible rows of the zoomed desktop")
	}
	q := s.input.(*recordedInput).q
	if len(q) == 0 || q[len(q)-1].buttons != rfb.ButtonLeft || !q[len(q)-1].move {
		t.Fatalf("panning interrupted the remote selection: %+v", q)
	}
	h.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: position})
	h.frame()
	stopped := s.origin
	h.frame()
	if s.origin != stopped || s.buttons != 0 {
		t.Fatal("selection kept panning after the mouse button was released")
	}
}
