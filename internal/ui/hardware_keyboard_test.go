package ui

import (
	"github.com/dyike/mirage/internal/rfb"
	"testing"
)

func TestNativeKeyboardReleaseAndLocalSettings(t *testing.T) {
	a := testApp(t)
	s := touchScreen()
	s.focused = true
	a.sess = &sessionView{a: a, screen: s}
	a.RemoteHardwareKey(rfb.XKControlL, true)
	a.RemoteHardwareKey(' ', true)
	a.RemoteHardwareKey(' ', false)
	a.RemoteHardwareKey(rfb.XKControlL, false)
	input := s.input.(*recordedInput)
	if len(input.q) != 4 {
		t.Fatalf("switch chord lost: %+v", input.q)
	}
	a.RemoteHardwareKey(rfb.XKShiftL, true)
	s.releaseAll()
	if len(s.nativeKeys) != 0 || input.q[len(input.q)-1].down {
		t.Fatal("focus loss left a key held")
	}
	a.RemoteHardwareKey(rfb.XKControlL, true)
	a.RemoteHardwareKey(',', true)
	if a.settings == nil || len(s.nativeKeys) != 0 {
		t.Fatal("local settings shortcut failed to release keyboard")
	}
	n := len(input.q)
	a.RemoteHardwareKey('a', true)
	if len(input.q) != n {
		t.Fatal("local settings input leaked to remote")
	}
}
