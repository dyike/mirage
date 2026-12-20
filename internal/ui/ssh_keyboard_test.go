package ui

import (
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestSSHSoftwareKeyboardExtensions(t *testing.T) {
	a := testApp(t)
	model := newTerminalModel(t)
	s := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolSSH, Host: "example.com"}, screen: newScreen(), terminal: model.engine}
	term := &terminalView{session: s, terminal: model}
	s.terminalView = term
	a.sess = s
	prefs := a.store.Preferences()
	prefs.SidebarCollapsed = true
	if err := a.store.SetPreferences(prefs); err != nil {
		t.Fatal(err)
	}
	h := &appHarness{root: a.WindowContent(), size: image.Pt(1024, 768)}
	h.frame()
	rows := term.rows
	h.click(t, "Keyboard", semantic.Button)
	if !term.keyboard {
		t.Fatal("keyboard did not open")
	}
	h.size.Y = 420
	h.frame()
	if term.rows >= rows {
		t.Fatal("terminal did not resize above keyboard")
	}
	h.click(t, "Control", semantic.Button)
	if !term.ctrl || !h.router.Source().Focused(term) {
		t.Fatal("Control did not latch or keyboard lost focus")
	}
	h.router.Queue(key.EditEvent{Text: "c"})
	h.frame()
	if len(model.keys) != 1 || model.keys[0].Code != 'c' || model.keys[0].Mod != uv.ModCtrl || term.ctrl {
		t.Fatalf("Ctrl+C: %+v", model.keys)
	}
	for _, label := range []string{"Escape", "Tab", "Left arrow", "Down arrow", "Up arrow", "Right arrow"} {
		h.click(t, label, semantic.Button)
	}
	want := []rune{uv.KeyEscape, uv.KeyTab, uv.KeyLeft, uv.KeyDown, uv.KeyUp, uv.KeyRight}
	if len(model.keys) != 7 {
		t.Fatalf("keys: %+v", model.keys)
	}
	for i, code := range want {
		if model.keys[i+1].Code != code {
			t.Fatalf("key %d: %+v", i, model.keys[i+1])
		}
	}
	if !term.keyboard || !h.router.Source().Focused(term) {
		t.Fatal("auxiliary keys lost keyboard focus")
	}
	dockRows := term.rows
	h.click(t, "Numbers", semantic.Button)
	seven := h.control(t, "7", semantic.Button)
	escape := h.control(t, "Escape", semantic.Button)
	if seven.Max.Y > escape.Min.Y || term.rows != dockRows {
		t.Fatal("numbers did not expand above common keys")
	}
	h.click(t, "Numbers", semantic.Button)
	h.click(t, "Keyboard extensions toggle", semantic.Button)
	if term.rows != dockRows {
		t.Fatal("closing numbers did not restore terminal height")
	}
	h.click(t, "Numbers", semantic.Button)
	h.click(t, "7", semantic.Button)
	if got := model.keys[len(model.keys)-1]; got.Code != '7' || got.Text != "7" {
		t.Fatalf("number key: %+v", got)
	}
	h.click(t, "Function keys", semantic.Button)
	h.click(t, "More keys", semantic.Button)
	for _, k := range []struct {
		label string
		code  rune
	}{{"Enter", uv.KeyEnter}, {"Backspace", uv.KeyBackspace}} {
		h.click(t, k.label, semantic.Button)
		if got := model.keys[len(model.keys)-1]; got.Code != k.code {
			t.Fatalf("%s: %+v", k.label, got)
		}
	}
	h.click(t, "Function keys", semantic.Button)
	if h.control(t, "F1", semantic.Button).Max.Y > h.control(t, "Escape", semantic.Button).Min.Y {
		t.Fatal("function keys replaced common keys")
	}
	h.click(t, "F1", semantic.Button)
	h.click(t, "F12", semantic.Button)
	if got := model.keys[len(model.keys)-2:]; got[0].Code != uv.KeyF1 || got[1].Code != uv.KeyF12 {
		t.Fatalf("function keys: %+v", got)
	}
	h.click(t, "Symbols", semantic.Button)
	if term.rows != dockRows {
		t.Fatal("symbols resized the terminal grid")
	}
	for _, label := range []string{"=", "{"} {
		revealDockKey(t, h, label)
		if h.control(t, label, semantic.Button).Max.Y > h.control(t, "Escape", semantic.Button).Min.Y {
			t.Fatal("symbols replaced common keys")
		}
	}
	if s.showFn || !s.showSymbols || s.showNumbers {
		t.Fatal("extension row toggles incorrect")
	}
	if !h.control(t, "/", semantic.Button).In(h.control(t, "Common keys", semantic.Unknown)) {
		t.Fatal("slash should remain in the SSH main row")
	}
	h.click(t, "/", semantic.Button)
	if got := model.keys[len(model.keys)-1]; got.Code != '/' || got.Text != "/" {
		t.Fatalf("slash key: %+v", got)
	}
	revealDockKey(t, h, "{")
	h.click(t, "{", semantic.Button)
	if got := model.keys[len(model.keys)-1]; got.Code != '{' || got.Text != "{" {
		t.Fatalf("symbol key: %+v", got)
	}
	if !h.router.Source().Focused(term) || !term.keyboard {
		t.Fatal("extension rows lost keyboard focus")
	}
	if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "ssh-ipad-keyboard.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, snapshotHarness(t, h)); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	h.click(t, "Hide keyboard", semantic.Button)
	if term.keyboard || a.softwareKeyboardActive {
		t.Fatal("keyboard did not close")
	}
}
