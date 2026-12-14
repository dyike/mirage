package ui

import (
	"github.com/dyike/mirage/pkg/protocol/rfb"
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
		{Keysym: rfb.XKControlL, Down: true}, {Keysym: 'c', Down: true}, {Keysym: 'c', Down: false}, {Keysym: rfb.XKControlL, Down: false},
		{Keysym: rfb.XKSuperL, Down: true}, {Keysym: 'q', Down: true}, {Keysym: 'q', Down: false}, {Keysym: rfb.XKSuperL, Down: false},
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

func TestNativeKeyboardSwapsAltAndCommand(t *testing.T) {
	a := testApp(t)
	s := touchScreen()
	s.focused, s.windowsKeyboard = true, true
	a.sess = &sessionView{a: a, screen: s}
	input := s.input.(*recordedInput)
	for _, pair := range [][2]uint32{
		{rfb.XKAltL, rfb.XKSuperL}, {rfb.XKAltL + 1, rfb.XKSuperL + 1},
		{rfb.XKSuperL, rfb.XKAltL}, {rfb.XKSuperL + 1, rfb.XKAltL + 1},
	} {
		local, remote := pair[0], pair[1]
		s.swapAltCommand = true
		input.q = nil
		a.RemoteHardwareKey(local, true)
		a.RemoteHardwareKey('c', true)
		a.RemoteHardwareKey('c', false)
		s.swapAltCommand = false
		a.RemoteHardwareKey(local, false)
		want := []inputEvent{
			{isKey: true, sym: remote, down: true},
			{isKey: true, sym: 'c', down: true}, {isKey: true, sym: 'c'},
			{isKey: true, sym: remote},
		}
		if !reflect.DeepEqual(input.q, want) {
			t.Fatalf("local modifier %#x: got %+v, want %+v", local, input.q, want)
		}
	}
	s.swapAltCommand = true
	input.q = nil
	a.RemoteHardwareKey(rfb.XKAltL, true)
	s.releaseAll()
	a.RemoteHardwareKey(rfb.XKAltL, false)
	if got := input.q; len(got) != 2 || got[1].sym != rfb.XKSuperL || got[1].down {
		t.Fatalf("focus loss did not release mapped Command exactly once: %+v", got)
	}
}
