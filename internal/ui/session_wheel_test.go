package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

func TestSessionWheelSelectsWithoutDisconnecting(t *testing.T) {
	a := testApp(t)
	haptics := 0
	a.haptic = func() { haptics++ }
	for i, proto := range []string{connection.ProtocolVNC, connection.ProtocolSSH, connection.ProtocolRDP, connection.ProtocolMac} {
		s := &sessionView{a: a, conn: connection.Profile{Name: []string{"Design workstation", "Production shell", "Windows desktop", "Studio Mac"}[i], Host: []string{"192.168.1.20", "deploy@server", "192.168.1.42", "studio.local"}[i], Proto: proto}, screen: touchScreen()}
		a.sessions = append(a.sessions, s)
	}
	a.sess = a.sessions[1]
	a.openSessionPicker()
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()
	if a.sessionWheel.index != 1 {
		t.Fatal("wheel did not start on current session")
	}
	wheel := h.control(t, "Session wheel", semantic.Unknown)
	h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(float32(wheel.Min.X+30), float32(wheel.Min.Y+30)), Scroll: f32.Pt(0, 40)})
	h.frame()
	h.frameAt(time.Now().Add(time.Second))
	if a.sessionWheel.index != 2 || a.sess != a.sessions[1] || haptics != 1 {
		t.Fatal("scroll must preview without switching")
	}
	h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(float32(wheel.Min.X+30), float32(wheel.Min.Y+30)), Scroll: f32.Pt(0, -40)})
	h.frame()
	h.frameAt(time.Now().Add(time.Second))
	if a.sessionWheel.index != 1 {
		t.Fatal("previous failed")
	}
	if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "session-wheel.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, snapshotHarness(t, h)); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	// Drag over a clickable row: the wheel must win over activation.
	at := f32.Pt(float32(wheel.Min.X+100), float32(wheel.Min.Y+114))
	h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: at})
	h.frame()
	h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: at.Sub(f32.Pt(0, 80))})
	h.frame()
	h.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: at.Sub(f32.Pt(0, 80))})
	h.frame()
	if a.sessionWheel.index != 2 || !a.sessionPicker || a.sess != a.sessions[1] || haptics != 3 {
		t.Fatalf("drag activated a row or failed to move: index=%d open=%v", a.sessionWheel.index, a.sessionPicker)
	}

	h.frameAt(time.Now().Add(time.Second))
	h.click(t, "Activate session: Windows desktop", semantic.Button)
	if a.sess != a.sessions[2] || a.sessionPicker || len(a.allSessions()) != 4 {
		t.Fatal("wheel activation lost sessions")
	}
	a.openSessionPicker()
	a.stepSessionWheel(100)
	if a.sessionWheel.index != 3 {
		t.Fatal("wheel overflow")
	}
	a.stepSessionWheel(-100)
	if a.sessionWheel.index != 0 {
		t.Fatal("wheel underflow")
	}
}

func TestSessionWheelHapticOnlyOnMobileSelectionChange(t *testing.T) {
	a := testApp(t)
	a.sessions = []*sessionView{{}, {}, {}}
	pulses := 0
	a.haptic = func() { pulses++ }
	a.stepSessionWheel(-1)
	a.stepSessionWheel(0)
	if pulses != 0 {
		t.Fatal("edge or stationary wheel vibrated")
	}
	a.stepSessionWheel(1)
	a.stepSessionWheel(1)
	a.stepSessionWheel(1)
	if pulses != 2 {
		t.Fatalf("want two selection pulses, got %d", pulses)
	}
	a.desktop = true
	a.stepSessionWheel(-1)
	if pulses != 2 {
		t.Fatal("desktop wheel vibrated")
	}
	a.desktop = false
	a.haptic = nil
	a.stepSessionWheel(-1)
}
