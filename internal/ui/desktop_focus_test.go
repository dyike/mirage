package ui

import (
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"testing"
)

func TestDesktopCaptureRequiresCanvasFocus(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	h.root = s.a.WindowContent()
	captured := false
	s.screen.keyboardCapture = func(active bool) { captured = active }
	h.frame()
	if captured {
		t.Fatal("connection alone captured the keyboard")
	}
	canvas := func() {
		h.click(t, "Remote desktop canvas", semantic.Unknown)
		h.frame()
		if !captured || !s.screen.focused {
			t.Fatal("canvas click failed to acquire keyboard")
		}
	}
	local := func() {
		t.Helper()
		h.frame()
		if captured || s.screen.focused || h.router.Source().Focused(s.screen) {
			t.Fatal("local control retained remote capture")
		}
		input := s.screen.input.(*recordedInput)
		n := len(input.q)
		s.a.RemoteHardwareKey('a', true)
		s.a.RemoteHardwareKey('a', false)
		if len(input.q) != n {
			t.Fatal("native keys leaked from local control")
		}
	}
	canvas()
	s.a.RemoteHardwareKey(rfb.XKControlL, true)
	if s.a.unifiedNavigation() {
		h.click(t, "Session tools", semantic.Button)
	}
	h.click(t, "Special keys", semantic.Button)
	local()
	if len(s.screen.nativeKeys) != 0 {
		t.Fatal("local click left a modifier held remotely")
	}
	canvas()
	if hasSessionControl(h, "Show connections") {
		h.click(t, "Show connections", semantic.Button)
	} else {
		h.click(t, "Hide connections", semantic.Button)
		h.click(t, "Show connections", semantic.Button)
	}
	local()
	h.typeIn(t, "Search session connections", "local")
	local()
	if s.a.lib.query != "local" {
		t.Fatal("sidebar search lost local input")
	}
	canvas()
	s.a.openSettings()
	h.frame()
	local()
	h.click(t, "Close settings", semantic.Button)
	local()
	canvas()
}
