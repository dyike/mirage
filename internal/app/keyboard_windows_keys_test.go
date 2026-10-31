package app

import (
	"github.com/dyike/mirage/internal/rfb"
	"testing"
)

func BenchmarkWindowsRemoteKeyboard(b *testing.B) {
	var s windowsKeyboardState
	b.ReportAllocs()
	for b.Loop() {
		s.event(0xa2, true, true)
		s.event(0x20, true, true)
		s.event(0x20, false, true)
		s.event(0xa2, false, true)
	}
}

func TestWindowsCaptureShortcutAndFocusLoss(t *testing.T) {
	var s windowsKeyboardState
	for _, step := range []struct {
		vk           uint32
		down, active bool
		sym          uint32
		consume      bool
	}{
		{0xa2, true, false, 0, false}, // local Ctrl must remain local
		{0xa2, false, false, 0, false},
		{0xa2, true, true, rfb.XKControlL, true},
		{0x20, true, true, ' ', true},
		{0x20, true, true, ' ', true}, // auto-repeat
		{0x20, false, true, ' ', true},
		{0xa2, false, false, 0, true}, // remote Ctrl up must not leak into local IME
		{'A', true, false, 0, false},
		{'A', false, false, 0, false},
		{0xa2, true, true, rfb.XKControlL, true},
		{0xa2, false, true, rfb.XKControlL, true},
	} {
		sym, consume := s.event(step.vk, step.down, step.active)
		if sym != step.sym || consume != step.consume {
			t.Fatalf("%+v: got %x %v", step, sym, consume)
		}
	}
}

func TestWindowsCaptureKeepsShiftedReleaseAndRightModifiers(t *testing.T) {
	var s windowsKeyboardState
	s.event(0xa1, true, true)
	if sym, _ := s.event('1', true, true); sym != '!' {
		t.Fatalf("shifted number = %x", sym)
	}
	s.event(0xa1, false, true)
	if sym, _ := s.event('1', false, true); sym != '!' {
		t.Fatalf("release changed = %x", sym)
	}
	if sym, _ := s.event(0xa3, true, true); sym != rfb.XKControlL+1 {
		t.Fatalf("right Ctrl = %x", sym)
	}
	if sym, _ := s.event('A', true, true); sym != 'a' {
		t.Fatalf("plain letter = %x", sym)
	}
}

func TestWindowsCaptureDoesNotMoveHeldKeysToNewSession(t *testing.T) {
	var s windowsKeyboardState
	s.event(0xa0, true, true)
	s.event('A', true, true)
	s.reset()
	if sym, consume := s.event('A', true, true); sym != 0 || !consume {
		t.Fatal("repeat leaked into next capture")
	}
	if sym, _ := s.event('B', true, true); sym != 'b' {
		t.Fatal("old Shift contaminated next capture")
	}
	if sym, consume := s.event(0xa0, false, false); sym != 0 || !consume {
		t.Fatal("old Shift release leaked locally")
	}
	if sym, consume := s.event('A', false, false); sym != 0 || !consume {
		t.Fatal("old release leaked locally")
	}
}
