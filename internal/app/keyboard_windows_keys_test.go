package app

import (
	"reflect"
	"testing"

	"github.com/dyike/mirage/pkg/protocol/rfb"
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
		want := []rfb.Key{{Keysym: control, Down: true}, {Keysym: 'c', Down: true}, {Keysym: 'c', Down: true}, {Keysym: 'c', Down: false}, {Keysym: control, Down: false}}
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

func TestWindowsPhysicalUSChords(t *testing.T) {
	for _, tc := range []struct {
		name                                                                        string
		modifier, modifierScan, flags, letter, letterScan, wantModifier, wantLetter uint32
	}{
		{"Control C with remapped letter", 0x11, 0x1d, 0, 'J', 0x2e, rfb.XKControlL, 'c'},
		{"right Control C", 0x11, 0x1d, 1, 'C', 0x2e, rfb.XKControlL + 1, 'c'},
		{"Command Q on AZERTY", 0x5b, 0x5b, 1, 'A', 0x10, rfb.XKSuperL, 'q'},
		{"right Command Q", 0x5c, 0x5c, 1, 'Q', 0x10, rfb.XKSuperL + 1, 'q'},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s windowsKeyboardState
			var got []rfb.Key
			mod := windowsPhysicalVK(tc.modifier, tc.modifierScan, tc.flags)
			letter := windowsPhysicalVK(tc.letter, tc.letterScan, 0)
			for _, step := range []struct {
				vk   uint32
				down bool
			}{{mod, true}, {letter, true}, {letter, false}, {mod, false}} {
				sym, consume := s.event(step.vk, step.down, true)
				if !consume {
					t.Fatal("remote chord leaked into local Windows/IME")
				}
				got = append(got, rfb.Key{Keysym: sym, Down: step.down})
			}
			want := []rfb.Key{{Keysym: tc.wantModifier, Down: true}, {Keysym: tc.wantLetter, Down: true}, {Keysym: tc.wantLetter, Down: false}, {Keysym: tc.wantModifier, Down: false}}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestWindowsPhysicalPunctuationAndFallback(t *testing.T) {
	for _, tc := range []struct{ vk, scan, flags, want uint32 }{
		{'M', 0x27, 0, 0xba}, {0xde, 0x10, 0, 'Q'},
		{0x25, 0x4b, 1, 0x25}, {0x64, 0x4b, 0, 0x64},
		{'C', 0, 0, 'C'}, {0xb3, 0, 0, 0xb3},
	} {
		if got := windowsPhysicalVK(tc.vk, tc.scan, tc.flags); got != tc.want {
			t.Fatalf("%+v: got %x", tc, got)
		}
	}
	var s windowsKeyboardState
	s.event(windowsPhysicalVK(0x10, 0x2a, 0), true, true)
	if sym, _ := s.event(windowsPhysicalVK('M', 0x27, 0), true, true); sym != ':' {
		t.Fatalf("US shifted punctuation = %x", sym)
	}
}
