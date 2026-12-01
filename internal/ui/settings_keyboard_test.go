package ui

import (
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

func TestKeyboardLayoutSettingsEditCancelAndSave(t *testing.T) {
	a := testApp(t)
	p := a.store.Preferences()
	p.KeyboardCustom = true
	p.KeyboardLayoutVersion = 1
	p.KeyboardKeys = []string{"escape", "ctrl", "input-source"}
	if err := a.store.SetPreferences(p); err != nil {
		t.Fatal(err)
	}
	a.openSettings()
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()
	h.click(t, "Keyboard Layout", semantic.Button)
	a.settings.moveKeyboardKey("ctrl", -1)
	h.frame()
	if !slices.Equal(a.settings.prefs.KeyboardKeys, []string{"ctrl", "escape", "input-source"}) {
		t.Fatal("reorder not applied")
	}
	h.click(t, "Remove escape", semantic.Button)
	h.click(t, "Add tab", semantic.Button)
	want := []string{"ctrl", "input-source", "tab"}
	if !slices.Equal(a.settings.prefs.KeyboardKeys, want) {
		t.Fatal("add/remove order wrong")
	}
	if !slices.Equal(a.store.Preferences().KeyboardKeys, p.KeyboardKeys) {
		t.Fatal("draft leaked before save")
	}
	a.closeSettings()
	a.openSettings()
	h.frame()
	if !slices.Equal(a.settings.prefs.KeyboardKeys, p.KeyboardKeys) {
		t.Fatal("cancel retained edits")
	}
	h.click(t, "Keyboard Layout", semantic.Button)
	a.settings.moveKeyboardKey("ctrl", -1)
	h.frame()
	h.click(t, "Remove escape", semantic.Button)
	h.click(t, "Add tab", semantic.Button)
	if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "keyboard-layout-settings.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, snapshotHarness(t, h)); err != nil {
			t.Fatal(err)
		}
	}
	h.click(t, "Save", semantic.Button)
	if a.settings != nil || !slices.Equal(store.OpenAt(a.store.Directory()).Preferences().KeyboardKeys, want) {
		t.Fatal("save did not persist")
	}
	for _, proto := range []string{connection.ProtocolSSH, connection.ProtocolVNC} {
		if proto == connection.ProtocolSSH {
			sshTabModel(t, a, "Shell", "host")
		} else {
			a.sess = &sessionView{a: a, conn: connection.Profile{Proto: proto}, screen: touchScreen()}
			a.sess.screen.keyBarPinned = true
		}
		h.frame()
		ctrl := h.control(t, "Control", semantic.Button)
		input := h.control(t, "Input source", semantic.Button)
		tab := h.control(t, "Tab", semantic.Button)
		if ctrl.Min.X >= input.Min.X || input.Min.X >= tab.Min.X || hasSessionControl(h, "Escape") {
			t.Fatalf("%s ignored layout", proto)
		}
	}
}
func TestKeyboardLayoutNormalizationAndReset(t *testing.T) {
	p := store.Preferences{KeyboardLayoutVersion: 1, KeyboardCustom: true, KeyboardKeys: []string{"ctrl", "unknown", "ctrl", "tab"}}
	if !slices.Equal(keyboardLayout(p), []string{"ctrl", "tab"}) {
		t.Fatal("invalid ids or duplicates retained")
	}
	a := testApp(t)
	a.openSettings()
	a.settings.prefs = p
	a.settings.prefs.KeyboardCustom = false
	a.settings.prefs.KeyboardKeys = nil
	if !slices.Equal(keyboardLayout(a.settings.prefs), defaultKeyboardKeys) {
		t.Fatal("reset failed")
	}
	if got := keyboardLayout(store.Preferences{KeyboardLayoutVersion: 1, KeyboardCustom: true}); len(got) != 0 {
		t.Fatal("empty customized row not respected")
	}
}

func TestKeyboardLayoutSaveClearsHiddenModifier(t *testing.T) {
	a := testApp(t)
	s, _, _ := sshTabModel(t, a, "Shell", "host")
	s.terminalView.ctrl = true
	a.openSettings()
	a.settings.setKeyboardLayout([]string{"escape"})
	a.settings.save()
	if s.terminalView.ctrl {
		t.Fatal("removed Control stayed latched invisibly")
	}
}

func TestKeyboardControlLayoutMigration(t *testing.T) {
	old := store.Preferences{KeyboardCustom: true, KeyboardKeys: []string{"ctrl", "tab"}}
	if got := keyboardLayout(old); !slices.Equal(got, []string{"ctrl", "tab", "extensions", "keyboard"}) {
		t.Fatalf("old controls lost: %v", got)
	}
	old.KeyboardLayoutVersion = 1
	if got := keyboardLayout(old); !slices.Equal(got, old.KeyboardKeys) {
		t.Fatal("removed controls came back")
	}
}
func TestReorderedKeyboardControlsWorkInBothProtocols(t *testing.T) {
	for _, proto := range []string{connection.ProtocolSSH, connection.ProtocolVNC} {
		t.Run(proto, func(t *testing.T) {
			a := testApp(t)
			p := a.store.Preferences()
			p.KeyboardCustom = true
			p.KeyboardLayoutVersion = 1
			p.KeyboardKeys = []string{"escape", "extensions", "keyboard"}
			if err := a.store.SetPreferences(p); err != nil {
				t.Fatal(err)
			}
			var s *sessionView
			if proto == connection.ProtocolSSH {
				s, _, _ = sshTabModel(t, a, "Shell", "host")
			} else {
				s = &sessionView{a: a, conn: connection.Profile{Proto: proto}, screen: touchScreen()}
				s.screen.keyBarPinned = true
				a.sess = s
			}
			a.openSettings()
			a.settings.keyboard = true
			h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
			h.frame()
			a.settings.moveKeyboardKey("keyboard", -1)
			h.frame()
			a.settings.moveKeyboardKey("keyboard", -1)
			h.frame()
			h.click(t, "Save", semantic.Button)
			want := []string{"keyboard", "escape", "extensions"}
			if !slices.Equal(keyboardLayout(store.OpenAt(a.store.Directory()).Preferences()), want) {
				t.Fatal("control order not persisted")
			}
			keyboard := h.control(t, "Keyboard", semantic.Button)
			escape := h.control(t, "Escape", semantic.Button)
			if keyboard.Min.X >= escape.Min.X {
				t.Fatal("keyboard control remained pinned on right")
			}
			h.click(t, "Keyboard", semantic.Button)
			h.click(t, "Hide keyboard", semantic.Button)
			if (s.terminalView != nil && s.terminalView.keyboard) || s.screen.keyboard {
				t.Fatal("moved hide button did not hide keyboard")
			}
			h.click(t, "Keyboard extensions toggle", semantic.Button)
			if !s.showExtra {
				t.Fatal("moved extension control did not expand")
			}
			h.click(t, "Keyboard extensions toggle", semantic.Button)
			if s.showExtra {
				t.Fatal("moved extension control did not collapse")
			}
			a.openSettings()
			a.settings.keyboard = true
			h.frame()
			h.click(t, "Remove keyboard", semantic.Button)
			h.click(t, "Save", semantic.Button)
			if hasSessionControl(h, "Keyboard") {
				t.Fatal("removed keyboard button remains")
			}
		})
	}
}

func TestKeyboardLayersEditIndependently(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	s := a.settings
	s.keyboard = true
	s.keyboardLayer = "extra"
	s.setKeyboardLayout([]string{"numbers", "char-31", "ctrl"})
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()
	a.settings.moveKeyboardKey("char-31", -1)
	h.frame()
	h.click(t, "Edit keyboard layer numbers", semantic.Button)
	s.setKeyboardLayout([]string{"tab", "char-32"})
	h.frame()
	a.settings.moveKeyboardKey("char-32", -1)
	h.frame()
	if len(a.store.Preferences().KeyboardLayers) != 0 {
		t.Fatal("draft leaked")
	}
	h.click(t, "Save", semantic.Button)
	p := store.OpenAt(a.store.Directory()).Preferences()
	if !slices.Equal(keyboardLayer(p, "extra"), []string{"char-31", "numbers", "ctrl"}) || !slices.Equal(keyboardLayer(p, "numbers"), []string{"char-32", "tab"}) {
		t.Fatal("layers overwritten or not saved")
	}
	if !slices.Equal(keyboardLayout(p), defaultKeyboardKeys) {
		t.Fatal("editing extra layers changed main")
	}
}

func TestMixedKeyboardLayersInBothProtocols(t *testing.T) {
	for _, proto := range []string{connection.ProtocolSSH, connection.ProtocolVNC} {
		t.Run(proto, func(t *testing.T) {
			a := testApp(t)
			p := a.store.Preferences()
			p.KeyboardLayers = map[string][]string{"extra": {"char-31", "numbers", "f2"}, "numbers": {"char-32", "tab", "symbols"}}
			if err := a.store.SetPreferences(p); err != nil {
				t.Fatal(err)
			}
			var s *sessionView
			if proto == connection.ProtocolSSH {
				s, _, _ = sshTabModel(t, a, "Shell", "host")
			} else {
				s = &sessionView{a: a, conn: connection.Profile{Proto: proto}, screen: touchScreen()}
				s.screen.keyBarPinned = true
				a.sess = s
			}
			h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
			h.frame()
			h.click(t, "Keyboard extensions toggle", semantic.Button)
			if s.keyBarHeight() != 2*keyRowHeight {
				t.Fatal("second row missing")
			}
			one := h.control(t, "1", semantic.Button)
			numbers := h.control(t, "Numbers", semantic.Button)
			f2 := h.control(t, "F2", semantic.Button)
			if one.Min.X >= numbers.Min.X || numbers.Min.X >= f2.Min.X {
				t.Fatal("mixed second row order ignored")
			}
			h.click(t, "Numbers", semantic.Button)
			if s.keyBarHeight() != 3*keyRowHeight {
				t.Fatal("third row missing")
			}
			two := h.control(t, "2", semantic.Button)
			if two.Min.Y >= one.Min.Y {
				t.Fatal("third layer not above second")
			}
			h.click(t, "Symbols", semantic.Button)
			if !s.showSymbols || s.showNumbers || s.keyBarHeight() != 3*keyRowHeight {
				t.Fatal("page switch added another layer")
			}
			h.click(t, "Keyboard extensions toggle", semantic.Button)
			if s.keyBarHeight() != keyRowHeight || s.showExtra || s.showSymbols {
				t.Fatal("collapse left a layer visible")
			}
		})
	}
}

func TestFloatingFunctionKeysKeepTerminalGrid(t *testing.T) {
	a := testApp(t)
	s, _, _ := sshTabModel(t, a, "Shell", "host")
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()
	canvas := h.control(t, "Terminal canvas", semantic.Unknown)
	if canvas.Max.Y != h.size.Y {
		t.Fatalf("floating row resized the terminal canvas: %v", canvas)
	}
	fullRows := s.terminalView.rows
	h.click(t, "Keyboard extensions toggle", semantic.Button)
	expanded := h.control(t, "Terminal canvas", semantic.Unknown)
	if expanded != canvas || s.terminalView.rows != fullRows {
		t.Fatal("expanding floating keys resized the terminal")
	}
	h.click(t, "Keyboard extensions toggle", semantic.Button)
	if restored := h.control(t, "Terminal canvas", semantic.Unknown); restored != canvas {
		t.Fatalf("canvas not restored: %v", restored)
	}
	h.click(t, "Keyboard", semantic.Button)
	if s.functionKeysFloat() || s.terminalView.rows >= fullRows {
		t.Fatal("typing controls did not move next to the system keyboard")
	}
	h.click(t, "Hide keyboard", semantic.Button)
	if restored := h.control(t, "Terminal canvas", semantic.Unknown); restored != canvas {
		t.Fatalf("hiding keyboard did not restore canvas: %v", restored)
	}
	h.click(t, "Collapse key bar", semantic.Button)
	if full := h.control(t, "Terminal canvas", semantic.Unknown); full.Max.Y != h.size.Y {
		t.Fatalf("collapsing the dock did not restore the full canvas: %v", full)
	}
}

func TestKeyboardDockCanFullyCollapseAndReopen(t *testing.T) {
	for _, proto := range []string{connection.ProtocolSSH, connection.ProtocolVNC} {
		t.Run(proto, func(t *testing.T) {
			a := testApp(t)
			var s *sessionView
			if proto == connection.ProtocolSSH {
				s, _, _ = sshTabModel(t, a, "Shell", "host")
			} else {
				s = &sessionView{a: a, conn: connection.Profile{Proto: proto}, screen: touchScreen()}
				s.screen.keyBarPinned = true
				a.sess = s
			}
			h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
			h.frame()
			h.click(t, "Numbers", semantic.Button)
			h.click(t, "Collapse key bar", semantic.Button)
			if !s.keyboardCollapsed || s.showExtra || s.showNumbers || hasSessionControl(h, "Common keys") {
				t.Fatal("collapse left keyboard rows visible")
			}
			h.click(t, "Keyboard", semantic.Button)
			if s.keyboardCollapsed || !hasSessionControl(h, "Common keys") {
				t.Fatal("launcher did not restore keys")
			}
			h.click(t, "Collapse key bar", semantic.Button)
			if hasSessionControl(h, "Common keys") {
				t.Fatal("cannot collapse while typing")
			}
		})
	}
}

func TestKeyboardGridDrag(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	a.settings.keyboard = true
	a.settings.setKeyboardLayout([]string{"escape", "tab", "ctrl"})
	h := &appHarness{root: el.Root(a), size: image.Pt(834, 1194)}
	h.frame()
	from := h.control(t, "Layout key escape", semantic.Unknown)
	to := h.control(t, "Layout key ctrl", semantic.Unknown)
	for _, e := range []pointer.Event{
		{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(float32(from.Min.X+20), float32(from.Min.Y+30))},
		{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(float32(to.Min.X+20), float32(to.Min.Y+30))},
		{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(float32(to.Min.X+20), float32(to.Min.Y+30))},
	} {
		h.router.Queue(e)
		h.frame()
	}
	if !slices.Equal(a.settings.prefs.KeyboardKeys, []string{"tab", "ctrl", "escape"}) {
		t.Fatalf("drag failed: %v", a.settings.prefs.KeyboardKeys)
	}
}

func TestKeyboardSettingsCenteredOnIPad(t *testing.T) {
	for _, size := range []image.Point{image.Pt(834, 1194), image.Pt(1194, 834)} {
		a := testApp(t)
		a.openSettings()
		h := &appHarness{root: el.Root(a), size: size}
		h.frame()
		h.click(t, "Keyboard Layout", semantic.Button)
		box := h.control(t, "Keyboard layout settings", semantic.Unknown)
		if box.Min.X != (size.X-box.Dx())/2 || box.Min.Y != (size.Y-box.Dy())/2 {
			t.Fatalf("not centered: viewport=%v panel=%v", size, box)
		}
	}
}
