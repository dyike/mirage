package ui

import (
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
)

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
