package ui

import (
	"github.com/dyike/mirage/internal/rfb"
	"reflect"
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

func TestNativeWindowsTerminalInterruptAndCommandQuit(t *testing.T) {
	a := testApp(t)
	s := touchScreen()
	s.focused, s.windowsKeyboard, s.textEvents = true, true, false
	a.sess = &sessionView{a: a, screen: s}
	keys := []rfb.Key{
		{rfb.XKControlL, true}, {'c', true}, {'c', false}, {rfb.XKControlL, false},
		{rfb.XKSuperL, true}, {'q', true}, {'q', false}, {rfb.XKSuperL, false},
	}
	var want []inputEvent
	for _, k := range keys {
		a.RemoteHardwareKey(k.Keysym, k.Down)
		want = append(want, inputEvent{isKey: true, sym: k.Keysym, down: k.Down})
	}
	if got := s.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
		t.Fatalf("remote shortcut changed: got %+v, want %+v", got, want)
	}
	if a.sess == nil || a.settings != nil || len(s.nativeKeys) != 0 {
		t.Fatal("remote shortcut affected local session or left modifiers held")
	}
}
