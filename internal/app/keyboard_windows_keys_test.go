package app

import (
	"reflect"
	"testing"

	"github.com/dyike/mirage/internal/rfb"
)

func TestWindowsCaptureResumesLocalControlBeforeTerminalShortcut(t *testing.T) {
	for _, ctrl := range []uint32{0xa2, 0xa3} {
		var s windowsKeyboardState
		if _, consume := s.event(ctrl, true, false); consume {
			t.Fatal("local Ctrl press was swallowed")
		}
		s.reset() // canvas acquired focus while Ctrl was already held
		var got []rfb.Key
		emit := func(sym uint32, down bool) { got = append(got, rfb.Key{Keysym: sym, Down: down}) }
		for _, step := range []struct {
			vk   uint32
			down bool
		}{{'C', true}, {'C', true}, {'C', false}, {ctrl, false}} {
			s.resumeModifiers(step.vk, true, emit)
			sym, consume := s.event(step.vk, step.down, true)
			if sym != 0 {
				emit(sym, step.down)
			}
			if consume != (step.vk != ctrl) {
				t.Fatalf("Ctrl release must reach both local Windows and the remote: vk=%x consume=%v", step.vk, consume)
			}
		}
		control := uint32(rfb.XKControlL) + ctrl - 0xa2
		want := []rfb.Key{{control, true}, {'c', true}, {'c', true}, {'c', false}, {control, false}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Ctrl+C lost modifier/order: got %+v, want %+v", got, want)
		}
		if sym, _ := s.event('A', true, true); sym != 'a' || s.held[ctrl] != 0 {
			t.Fatal("Ctrl stayed held after terminal interrupt")
		}
	}
}

func TestWindowsResumedModifierReleaseAfterFocusLoss(t *testing.T) {
	var s windowsKeyboardState
	s.event(0xa0, true, false)
	s.resumeModifiers('A', true, func(uint32, bool) {})
	if sym, _ := s.event('A', true, true); sym != 'A' {
		t.Fatal("resumed Shift was not applied to the captured key")
	}
	s.reset()
	s.resumeModifiers('B', true, func(uint32, bool) { t.Fatal("old remote modifier migrated into another capture") })
	if sym, consume := s.event(0xa0, false, false); sym != 0 || consume {
		t.Fatal("focus loss swallowed the resumed local Shift release")
	}
}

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
