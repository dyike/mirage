package ui

import (
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"image"
	"testing"
)

func TestSSHCommonModifiersAndLocalInput(t *testing.T) {
	a := testApp(t)
	s, m, _ := sshTabModel(t, a, "Shell", "host")
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 600)}
	h.frame()
	for _, label := range []string{"Escape", "Tab", "Control", "Shift", "Alt", "Input source", "Left arrow", "Down arrow", "Up arrow", "Right arrow", "Keyboard extensions toggle", "Keyboard"} {
		if b := h.control(t, label, semantic.Button); !b.In(image.Rectangle{Max: h.size}) {
			t.Fatalf("%s hidden: %v", label, b)
		}
	}
	h.click(t, "Keyboard", semantic.Button)
	h.click(t, "Control", semantic.Button)
	h.click(t, "Shift", semantic.Button)
	h.router.Queue(key.EditEvent{Text: "c"})
	h.frame()
	if len(m.keys) != 1 || m.keys[0].Code != 'c' || m.keys[0].Mod != uv.ModCtrl|uv.ModShift {
		t.Fatalf("Ctrl+Shift: %+v", m.keys)
	}
	if s.terminalView.dockModifiers() != 0 {
		t.Fatal("modifier did not release")
	}
	h.click(t, "Shift", semantic.Button)
	h.router.Queue(key.EditEvent{Text: "a"})
	h.frame()
	if got := m.keys[len(m.keys)-1]; got.Code != 'A' || got.Mod != uv.ModShift {
		t.Fatalf("Shift+A: %+v", got)
	}
	switched := 0
	a.switchInputSource = func(done func(error)) { switched++; done(nil) }
	count := len(m.keys)
	h.click(t, "Input source", semantic.Button)
	if switched != 1 || len(m.keys) != count {
		t.Fatal("local input switch sent remote key")
	}
	h.click(t, "Alt", semantic.Button)
	h.click(t, "Alt", semantic.Button)
	if s.terminalView.dockModifiers() != 0 {
		t.Fatal("second tap did not cancel modifier")
	}
}
func TestTerminalShiftedSymbols(t *testing.T) {
	for _, tc := range []struct{ in, out rune }{{'1', '!'}, {92, '|'}, {39, 34}, {'/', '?'}, {'a', 'A'}} {
		if got := terminalDockEvent(tc.in, uv.ModShift); got.Code != tc.out {
			t.Fatalf("%c -> %c, want %c", tc.in, got.Code, tc.out)
		}
	}
}
