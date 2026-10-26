package app

import (
	"testing"

	"github.com/dyike/keel/gio/io/key"
)

func TestIOSHardwareKeyNames(t *testing.T) {
	tests := []struct {
		usage uint32
		chars string
		want  key.Name
	}{
		{0x04, "a", "A"},
		{0x1e, "1", "1"},
		{0x28, "\r", key.NameReturn},
		{0x4c, "", key.NameDeleteForward},
		{0x50, "", key.NameLeftArrow},
		{0x3a, "", key.NameF1},
		{0x43, "", key.NameF10},
		{0x45, "", key.NameF12},
		{0x68, "", "F13"},
		{0x73, "", "F24"},
		{0x39, "", "CapsLock"},
		{0xe3, "", key.NameCommand},
	}
	for _, test := range tests {
		got, ok := iosHardwareKeyName(test.usage, test.chars)
		if !ok || got != test.want {
			t.Errorf("usage %#x characters %q: got %q, %v; want %q", test.usage, test.chars, got, ok, test.want)
		}
	}
	if got, ok := iosHardwareKeyName(0xffff, ""); ok || got != "" {
		t.Fatalf("unsupported key became %q, %v", got, ok)
	}
}

func TestIOSHardwareModifiers(t *testing.T) {
	flags := uintptr(1<<17 | 1<<18 | 1<<19 | 1<<20)
	want := key.ModShift | key.ModCtrl | key.ModAlt | key.ModCommand
	if got := iosHardwareModifiers(flags); got != want {
		t.Fatalf("got modifiers %v, want %v", got, want)
	}
	if got := iosHardwareModifiers(1 << 16); got != 0 {
		t.Fatalf("Caps Lock became a held modifier: %v", got)
	}
}

func TestIOSRawKeyCapturePreservesComposedText(t *testing.T) {
	if iosCaptureRawKey(0x04, 0, false) || iosCaptureRawKey(0x1e, 1<<17, false) {
		t.Fatal("plain and shifted text should stay on UIKit's composition path")
	}
	if !iosCaptureRawKey(0x04, 1<<20, false) {
		t.Fatal("Command shortcut was not captured as raw input")
	}
	if !iosCaptureRawKey(0x50, 0, false) {
		t.Fatal("arrow key was not captured as raw input")
	}
	if iosCaptureRawKey(0x28, 0, true) {
		t.Fatal("IME confirmation key bypassed the active composition")
	}
}

func TestIOSInputLanguageShortcutStaysLocal(t *testing.T) {
	for _, composing := range []bool{false, true} {
		for _, flags := range []uintptr{1 << 18, 1<<18 | 1<<17, 1<<18 | 1<<16} {
			if iosCaptureRawKey(0x2c, flags, composing) {
				t.Fatalf("local input-language shortcut was captured: flags=%#x composing=%v", flags, composing)
			}
		}
	}
	if !iosCaptureRawKey(0x2c, 1<<20, false) || !iosCaptureRawKey(0x04, 1<<18, false) {
		t.Fatal("reserving input-language switching swallowed unrelated remote shortcuts")
	}
}
