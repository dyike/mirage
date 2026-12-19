package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
)

func TestMacAdaptiveDisplayPreservesSavedChoice(t *testing.T) {
	a := testApp(t)
	e := newEditor(a, connection.Profile{})
	if e.c.Proto != connection.ProtocolMac || !e.adaptive.Value() {
		t.Fatal("new Mac connection should adapt its desktop")
	}
	for _, proto := range []string{connection.ProtocolMac, connection.ProtocolVNC} {
		e = newEditor(a, connection.Profile{Host: "nearby.local", Proto: proto})
		if !e.adaptive.Value() {
			t.Fatalf("adding a nearby %s should adapt its desktop", proto)
		}
		preview := New(Options{Host: "nearby.local", Proto: proto, Connect: true}, a.store, a.vault)
		if preview.autoConnect == nil || !preview.autoConnect.AdaptiveDisplay {
			t.Fatalf("direct %s connections should use the same default as the editor", proto)
		}
	}
	for _, enabled := range []bool{false, true} {
		e = newEditor(a, connection.Profile{ID: "saved", Proto: connection.ProtocolMac, AdaptiveDisplay: enabled})
		if e.adaptive.Value() != enabled {
			t.Fatal("editing overwrote the saved adaptive display choice")
		}
	}
}

// Compare the handshake dimensions from the connecting page with the actual
// screen widget after the session opens, including fractional inset rounding.
func TestInitialMacCanvasMatchesConnectedLayout(t *testing.T) {
	for _, tc := range []struct {
		name string
		size image.Point
	}{
		{"phone portrait", image.Pt(1206, 2622)},
		{"phone landscape", image.Pt(2622, 1206)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, h := toolbarHarness(t, 2)
			s.conn.Proto = connection.ProtocolMac
			s.hideBar, s.sidebarCollapsed, s.connecting = true, true, true
			if tc.size.X > tc.size.Y {
				s.a.safeLeft, s.a.safeRight = 59.5, 59.5
			} else {
				s.a.safeTop = 59.5
			}
			s.a.safeBottom = 21
			h.root, h.size = s.a.WindowContent(), tc.size
			h.metric = unit.Metric{PxPerDp: 2.625, PxPerSp: 2.625}
			h.frame()
			initial := s.a.safeCanvasSize()
			s.connecting = false
			h.frame()
			if actual := s.screen.viewSize; actual != initial {
				t.Fatalf("requested %v at connect, rendered %v", initial, actual)
			}
		})
	}
}

func TestAdaptiveCanvasIgnoresKeyboardAndFollowsRotation(t *testing.T) {
	s := &screen{uiW: 1600, uiH: 1000, zoom: 1}
	var requests []image.Point
	s.onCanvas = func(size image.Point) { requests = append(requests, size) }
	s.transform(image.Pt(1600, 1000))
	s.keyboard = true
	s.keyboardView = image.Pt(1600, 1000)
	s.transform(image.Pt(1600, 600))
	if len(requests) != 1 {
		t.Fatal("keyboard opening changed the remote resolution")
	}
	s.transform(image.Pt(1000, 1600))
	if len(requests) != 2 || requests[1] != image.Pt(1000, 1600) {
		t.Fatal("rotation did not update the remote viewport", requests)
	}
}

// The half-resolution switch is rebuilt by every frame of the display
// panel; a tap spans frames and must still turn it on, then off.
func TestServerScaleSwitchTogglesAcrossFrames(t *testing.T) {
	s, h := toolbarHarness(t, 2)
	s.conn.Proto = connection.ProtocolMac
	s.client = &session.Client{}
	sent := make(chan float64, 2)
	s.scaleRemote = func(f float64) error { sent <- f; return nil }
	s.panel = "display"
	h.frame()
	for _, want := range []float64{0.5, 1} {
		bounds := h.control(t, "", semantic.Switch)
		at := f32.Pt(float32(bounds.Min.X+bounds.Dx()/2), float32(bounds.Min.Y+bounds.Dy()/2))
		h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: at, Time: time.Second})
		h.frame() // the panel renders again between press and release
		h.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: at, Time: time.Second + 80*time.Millisecond})
		h.frame()
		select {
		case got := <-sent:
			if got != want {
				t.Fatalf("scale %v, want %v", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("tap did not change the scale to %v", want)
		}
		if s.serverScale != (want < 1) {
			t.Fatalf("switch state %v after asking for %v", s.serverScale, want)
		}
		h.frame()
	}
}

func TestMacDesktopHandshakeMatchesFirstCanvas(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		s, h := toolbarHarness(t, 1)
		a := s.a
		a.desktop = true
		a.sess = nil
		h.root = a.WindowContent()
		if !a.unifiedNavigation() {
			t.Skip("requires unified titlebar")
		}
		h.size = image.Pt(1280, 840)
		h.metric = unit.Metric{PxPerDp: scale, PxPerSp: scale}
		h.frame()
		initial := a.viewPx
		a.sess = s
		s.hideBar, s.sidebarCollapsed = true, true
		s.screen.uiW, s.screen.uiH = initial.X, initial.Y
		h.frame()
		if actual := s.screen.viewSize; actual != initial {
			t.Errorf("scale %v: handshake %v, first canvas %v", scale, initial, actual)
		}
	}
}
