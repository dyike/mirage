package ui

import (
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

func TestKeyboardLayoutSettingsPersistImmediately(t *testing.T) {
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
	h.click(t, "Extra Key Bar", semantic.Button)
	a.settings.moveKeyboardKey("ctrl", -1)
	h.frame()
	if !slices.Equal(a.settings.prefs.KeyboardKeys, []string{"ctrl", "escape", "input-source"}) {
		t.Fatal("reorder not applied")
	}
	h.click(t, "Edit key bar", semantic.Button)
	h.click(t, "Layout key escape", semantic.Button)
	h.click(t, "Remove selected key", semantic.Button)
	h.click(t, "Add keys", semantic.Button)
	h.revealControl(t, "Keyboard layout content", "Add tab", semantic.Button)
	h.click(t, "Add tab", semantic.Button)
	want := []string{"ctrl", "input-source", "tab"}
	if !slices.Equal(a.settings.prefs.KeyboardKeys, want) {
		t.Fatal("add/remove order wrong")
	}
	// Layout edits are applied and stored as they happen.
	if !slices.Equal(store.OpenAt(a.store.Directory()).Preferences().KeyboardKeys, want) {
		t.Fatal("layout edits were not stored immediately")
	}
	a.closeSettings()
	a.openSettings()
	h.frame()
	if !slices.Equal(a.settings.prefs.KeyboardKeys, want) {
		t.Fatal("reopening settings lost the stored layout")
	}
	h.click(t, "Extra Key Bar", semantic.Button)
	h.frame()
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
	h.click(t, "Back to Settings", semantic.Button)
	h.click(t, "Close settings", semantic.Button)
	if a.settings != nil || !slices.Equal(store.OpenAt(a.store.Directory()).Preferences().KeyboardKeys, want) {
		t.Fatal("closing did not keep the stored layout")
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
	s, terminal, _ := sshTabModel(t, a, "Shell", "host")
	h := &appHarness{root: el.Root(a), size: image.Pt(834, 600)}
	h.frame()
	h.click(t, "Control", semantic.Button)
	h.click(t, "Control", semantic.Button)
	a.openSettings()
	a.settings.removeKeyboardKey("ctrl")
	a.settings.save()
	s.terminalView.focusRequested = true
	h.frame()
	h.router.Queue(key.EditEvent{Text: "c"})
	h.frame()
	if len(terminal.keys) != 0 || !slices.Equal(terminal.text, []string{"c"}) {
		t.Fatalf("typing c after removing locked Ctrl sent keys=%v text=%q", terminal.keys, terminal.text)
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
			want := []string{"keyboard", "escape", "extensions"}
			if !slices.Equal(keyboardLayout(store.OpenAt(a.store.Directory()).Preferences()), want) {
				t.Fatal("control order not persisted")
			}
			// Close the sheet so the rearranged key bar is reachable.
			h.click(t, "Back to Settings", semantic.Button)
			h.click(t, "Close settings", semantic.Button)
			h.frame()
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
			h.click(t, "Edit key bar", semantic.Button)
			h.click(t, "Layout key keyboard", semantic.Button)
			h.click(t, "Remove selected key", semantic.Button)
			h.click(t, "Back to Settings", semantic.Button)
			h.click(t, "Close settings", semantic.Button)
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
	h.click(t, "Edit key bar", semantic.Button)
	h.click(t, "Layout options", semantic.Button)
	h.click(t, "Edit keyboard layer numbers", semantic.Button)
	s.setKeyboardLayout([]string{"tab", "char-32"})
	h.frame()
	a.settings.moveKeyboardKey("char-32", -1)
	h.frame()
	// Every layer edit is written through as it happens.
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
			if s.keyBarHeight() != 3*keyRowHeight || !s.showShortcuts {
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
			one = h.control(t, "1", semantic.Button)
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

func TestTerminalGridFitsAboveExpandedKeys(t *testing.T) {
	a := testApp(t)
	useFixedKeyBar(t, a)
	s, _, _ := sshTabModel(t, a, "Shell", "host")
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()
	canvas := h.control(t, "Terminal canvas", semantic.Unknown)
	if canvas.Max.Y != h.control(t, "Keyboard extensions", semantic.Unknown).Min.Y {
		t.Fatalf("dock covers the terminal canvas: %v", canvas)
	}
	fullRows := s.terminalView.rows
	h.click(t, "Keyboard extensions toggle", semantic.Button)
	expanded := h.control(t, "Terminal canvas", semantic.Unknown)
	if expanded.Max.Y >= canvas.Max.Y || s.terminalView.rows >= fullRows {
		t.Fatal("expanding the dock did not reserve terminal rows")
	}
	h.click(t, "Keyboard extensions toggle", semantic.Button)
	if restored := h.control(t, "Terminal canvas", semantic.Unknown); restored != canvas {
		t.Fatalf("canvas not restored: %v", restored)
	}
	h.click(t, "Keyboard", semantic.Button)
	if s.functionKeysFloat() || s.terminalView.rows != fullRows {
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
	h.click(t, "Edit key bar", semantic.Button)
	from := h.control(t, "Layout key escape", semantic.Button)
	to := h.control(t, "Layout key ctrl", semantic.Button)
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

func TestKeyboardPreviewCanvasMeetsKeyBar(t *testing.T) {
	for _, size := range []image.Point{{390, 844}, {834, 1194}} {
		a := testApp(t)
		a.openSettings()
		a.settings.keyboard = true
		h := &appHarness{root: el.Root(a), size: size}
		h.frame()
		for _, profile := range []string{"desktop", "ssh"} {
			h.click(t, "Keyboard profile "+profile, semantic.Button)
			canvas := h.control(t, "Keyboard sample canvas", semantic.Unknown)
			bar := h.control(t, "Keyboard layout preview", semantic.Unknown)
			if canvas.Max.Y != bar.Min.Y || canvas.Min.X != bar.Min.X || canvas.Max.X != bar.Max.X {
				t.Fatalf("%v %s: preview canvas %v and key bar %v do not align", size, profile, canvas, bar)
			}
		}
	}
}

func TestKeyboardSettingsKeepParentSheetBounds(t *testing.T) {
	for _, size := range []image.Point{{390, 844}, {834, 1194}, {1194, 834}} {
		a := testApp(t)
		a.openSettings()
		h := &appHarness{root: el.Root(a), size: size}
		h.frame()
		parent := h.control(t, "Settings page", semantic.Unknown)
		for _, action := range []string{"Extra Key Bar", "Edit key bar", "Finish editing"} {
			h.click(t, action, semantic.Button)
			if box := h.control(t, "Keyboard layout settings", semantic.Unknown); box != parent {
				t.Fatalf("%v after %q: settings sheet %v, keyboard sheet %v", size, action, parent, box)
			}
		}
	}
}

func TestKeyboardIndependentDesktopAndSSHProfilesWithPresets(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	a.settings.keyboard = true
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()

	// Applying Compact preset on Remote Desktop must not clobber SSH defaults.
	h.click(t, "Edit key bar", semantic.Button)
	h.click(t, "Layout options", semantic.Button)
	h.click(t, "Preset Compact", semantic.Button)
	h.click(t, "Back to Settings", semantic.Button)
	h.click(t, "Close settings", semantic.Button)
	saved := store.OpenAt(a.store.Directory()).Preferences()
	if !saved.KeyboardCustom || saved.SSHKeyboardCustom {
		t.Fatalf("unexpected custom flags after desktop preset: %+v", saved)
	}
	if !slices.Equal(keyboardLayoutFor(saved, connection.ProtocolSSH, true), defaultSSHKeyboardKeys) {
		t.Fatal("customizing Remote Desktop overwrote SSH default layout")
	}

	// Switching to SSH Terminal profile customizes SSH independently.
	a.openSettings()
	a.settings.keyboard = true
	h.frame()
	h.click(t, "Keyboard profile ssh", semantic.Button)
	h.click(t, "Edit key bar", semantic.Button)
	h.click(t, "Layout options", semantic.Button)
	h.click(t, "Preset Vim / Tmux", semantic.Button)
	h.click(t, "Back to Settings", semantic.Button)
	h.click(t, "Close settings", semantic.Button)
	saved = store.OpenAt(a.store.Directory()).Preferences()
	if !saved.SSHKeyboardCustom || !slices.Equal(keyboardLayoutFor(saved, connection.ProtocolSSH, true), sshKeyboardPresets[1].keys) {
		t.Fatalf("SSH preset not saved: %+v", saved.SSHKeyboardKeys)
	}
	if !slices.Equal(keyboardLayoutFor(saved, connection.ProtocolMac, false), desktopKeyboardPresets[1].keys) {
		t.Fatal("editing SSH profile altered Remote Desktop layout")
	}
}

func TestKeyboardPreviewTapSelectionInspectorAndPinnedInsertion(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	a.settings.keyboard = true
	h := &appHarness{root: el.Root(a), size: image.Pt(834, 1194)}
	h.frame()

	// Tap "Preview Tab" directly inside the live dark preview bar to select it.
	previewTab := h.control(t, "Preview Tab", semantic.Unknown)
	at := f32.Pt(float32(previewTab.Min.X+previewTab.Dx()/2), float32(previewTab.Min.Y+previewTab.Dy()/2))
	h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: at})
	h.frame()
	h.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: at})
	h.frame()
	if a.settings.keyboardSelected != "tab" {
		t.Fatalf("tapping preview key did not select tab: got %q", a.settings.keyboardSelected)
	}

	// Move Tab left ahead of Escape via the conflict-free inspector button.
	h.click(t, "Move key left", semantic.Button)
	if got := a.settings.currentLayerKeys(); got[0] != "tab" || got[1] != "escape" {
		t.Fatalf("inspector Move key left failed: %v", got)
	}

	// Adding an ordinary key inserts before trailing dock controls so they stay pinned right.
	h.click(t, "Add keys", semantic.Button)
	h.click(t, "Add enter", semantic.Button)
	got := a.settings.currentLayerKeys()
	tail := got[len(got)-4:]
	if !slices.Equal(tail, []string{"enter", "extensions", "collapse", "keyboard"}) {
		t.Fatalf("added key broke trailing dock controls: tail=%v", tail)
	}

	// Category tabs expose categorized keys cleanly.
	h.click(t, "Key category Navigation", semantic.Button)
	h.click(t, "Add home", semantic.Button)
	h.click(t, "Done adding keys", semantic.Button)
	h.control(t, "Layout key home", semantic.Button)
	if !slices.Contains(a.settings.currentLayerKeys(), "home") {
		t.Fatal("categorized Navigation drawer did not add Home")
	}

	if dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); dir != "" {
		saveSnap := func(name string, size image.Point, dark bool, setup func(*settings, *appHarness)) {
			defer applyTheme(false)
			app := testApp(t)
			if dark {
				p := app.store.Preferences()
				p.Appearance = "dark"
				_ = app.store.SetPreferences(p)
				applyTheme(true)
			}
			app.openSettings()
			app.settings.keyboard = true
			sh := &appHarness{root: el.Root(app), size: size.Mul(2), metric: unit.Metric{PxPerDp: 2, PxPerSp: 2}}
			sh.frame()
			if setup != nil {
				setup(app.settings, sh)
			}
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, snapshotHarness(t, sh)); err != nil {
				t.Fatal(err)
			}
		}
		saveSnap("redesign-phone-portrait-light.png", image.Pt(390, 844), false, nil)
		saveSnap("redesign-phone-portrait-extra.png", image.Pt(390, 844), false, func(s *settings, sh *appHarness) {
			sh.click(t, "Edit key bar", semantic.Button)
			sh.click(t, "Layout options", semantic.Button)
			sh.click(t, "Edit keyboard layer extra", semantic.Button)
		})
		saveSnap("redesign-phone-portrait-dark.png", image.Pt(390, 844), true, func(s *settings, sh *appHarness) {
			sh.click(t, "Keyboard profile ssh", semantic.Button)
			sh.click(t, "Edit key bar", semantic.Button)
			sh.click(t, "Layout options", semantic.Button)
			sh.click(t, "Preset Vim / Tmux", semantic.Button)
		})
		saveSnap("redesign-phone-landscape.png", image.Pt(844, 390), false, nil)
		saveSnap("redesign-ipad-landscape.png", image.Pt(1194, 834), false, func(s *settings, sh *appHarness) {
			sh.click(t, "Edit key bar", semantic.Button)
			sh.click(t, "Add keys", semantic.Button)
			sh.click(t, "Key category 123 & #+=", semantic.Button)
		})
		saveSnap("redesign-settings-main.png", image.Pt(390, 844), false, func(s *settings, sh *appHarness) {
			s.keyboard = false
			sh.frame()
			body := sh.control(t, "Settings content", semantic.Unknown)
			sh.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse,
				Position: f32.Pt(float32(body.Min.X+100), float32(body.Min.Y+100)), Scroll: f32.Pt(0, 2000)})
			sh.frame()
		})
		saveSnap("redesign-wireguard-import.png", image.Pt(390, 844), false, func(s *settings, sh *appHarness) {
			s.keyboard = false
			s.a.tunnelImport = newTunnelImport(s.a, "")
			sh.frame()
			sh.click(t, "Name", semantic.Editor)
		})
		saveSnap("redesign-privacy-policy.png", image.Pt(390, 844), false, func(s *settings, sh *appHarness) {
			s.keyboard = false
			s.privacy = true
			sh.frame()
		})
	}
}

func TestKeyboardSettingsVerticalTouchScrollOverKeyGrid(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	a.settings.keyboard = true
	// A long custom row extends beyond the viewport even with layout options collapsed.
	a.settings.setKeyboardLayout(append(a.settings.currentLayerKeys(), defaultKeyboardLayer("fn")...))
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 480)}
	h.frame()
	h.click(t, "Edit key bar", semantic.Button)
	h.click(t, "Layout options", semantic.Button)

	beforeKeys := slices.Clone(a.settings.currentLayerKeys())
	beforeCtrl := h.control(t, "Layout key ctrl", semantic.Button)
	start := f32.Pt(float32(beforeCtrl.Min.X+beforeCtrl.Dx()/2), float32(beforeCtrl.Min.Y+beforeCtrl.Dy()/2))

	// Vertical touch swipe starting directly on a key card must scroll the page,
	// not get hijacked by grid drag-reorder.
	for i, ev := range []pointer.Event{
		{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: start},
		{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: start.Add(f32.Pt(2, -24))},
		{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: start.Add(f32.Pt(4, -180))},
		{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: start.Add(f32.Pt(4, -180))},
	} {
		ev.Time = time.Duration(i*16) * time.Millisecond
		h.router.Queue(ev)
		h.frame()
	}

	afterCtrl := h.control(t, "Layout key ctrl", semantic.Button)
	if afterCtrl.Min.Y >= beforeCtrl.Min.Y-100 {
		t.Fatalf("vertical touch swipe over key grid did not scroll page: before=%v after=%v", beforeCtrl, afterCtrl)
	}
	if !slices.Equal(a.settings.currentLayerKeys(), beforeKeys) {
		t.Fatalf("vertical scroll accidentally reordered keys: %v -> %v", beforeKeys, a.settings.currentLayerKeys())
	}
}

func TestKeyboardEditorWrapsReorderedKeyIntoView(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	a.settings.keyboard = true
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()

	h.click(t, "Edit key bar", semantic.Button)
	h.click(t, "Layout key escape", semantic.Button)
	preview := h.control(t, "Keyboard arrangement grid", semantic.Unknown)
	// Move Escape rightward past the 7-column visible window on a 390 dp phone.
	for range 9 {
		h.click(t, "Move key right", semantic.Button)
	}
	h.frame()
	movedEsc := h.control(t, "Layout key escape", semantic.Button)
	if !movedEsc.In(preview) {
		t.Fatalf("preview strip did not auto-scroll to keep moved key visible: esc=%v preview=%v", movedEsc, preview)
	}
}

func TestDockHorizontalTouchScrollAndRowToggleRetention(t *testing.T) {
	a := testApp(t)
	s := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolMac}, screen: touchScreen()}
	s.screen.keyBarPinned = true
	a.sess = s
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()

	tab := h.control(t, "Tab", semantic.Button)
	start := f32.Pt(float32(tab.Min.X+tab.Dx()/2), float32(tab.Min.Y+tab.Dy()/2))
	// Touch-drag horizontally across the key bar to reveal off-screen keys.
	for i, ev := range []pointer.Event{
		{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: start},
		{Kind: pointer.Move, Source: pointer.Touch, PointerID: 2, Position: start.Add(f32.Pt(-20, 1))},
		{Kind: pointer.Move, Source: pointer.Touch, PointerID: 2, Position: start.Add(f32.Pt(-300, 2))},
		{Kind: pointer.Release, Source: pointer.Touch, PointerID: 2, Position: start.Add(f32.Pt(-300, 2))},
	} {
		ev.Time = time.Duration(i*16) * time.Millisecond
		h.router.Queue(ev)
		h.frame()
	}

	if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
		t.Fatalf("horizontal swipe on dock accidentally sent key input: %+v", q)
	}
	inputSrc := h.control(t, "Input source", semantic.Button)
	row := h.control(t, "Common keys", semantic.Unknown)
	if !inputSrc.In(row) {
		t.Fatalf("horizontal touch drag did not reveal Input source: %v in %v", inputSrc, row)
	}

	// Expanding and collapsing Extra keys must NOT reset Common keys' scroll offset!
	h.click(t, "Keyboard extensions toggle", semantic.Button)
	if afterExpand := h.control(t, "Input source", semantic.Button); afterExpand.Min.X != inputSrc.Min.X {
		t.Fatalf("expanding extra row reset main dock scroll offset: before=%v after=%v", inputSrc, afterExpand)
	}
	h.click(t, "Keyboard extensions toggle", semantic.Button)
	if afterCollapse := h.control(t, "Input source", semantic.Button); afterCollapse.Min.X != inputSrc.Min.X {
		t.Fatalf("collapsing extra row reset main dock scroll offset: before=%v after=%v", inputSrc, afterCollapse)
	}
}

func TestKeyboardSettingsSwipeBackToSettings(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	a.settings.keyboard = true
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()

	sheet := h.control(t, "Keyboard layout settings", semantic.Unknown)
	y := float32(sheet.Min.Y + sheet.Dy()/2)
	// Swiping rightward from the middle of the screen must NOT accidentally pop back.
	for i, ev := range []pointer.Event{
		{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(140, y)},
		{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(240, y+2)},
		{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(240, y+2)},
	} {
		ev.Time = time.Duration(i*16) * time.Millisecond
		h.router.Queue(ev)
		h.frame()
	}
	if a.settings == nil || !a.settings.keyboard {
		t.Fatal("mid-screen swipe closed Extra Key Bar")
	}

	// Swiping rightward from the left edge (<= 28dp) returns cleanly to Settings.
	for i, ev := range []pointer.Event{
		{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: f32.Pt(10, y)},
		{Kind: pointer.Move, Source: pointer.Touch, PointerID: 2, Position: f32.Pt(90, y+4)},
		{Kind: pointer.Release, Source: pointer.Touch, PointerID: 2, Position: f32.Pt(90, y+4)},
	} {
		ev.Time = time.Duration(i*16) * time.Millisecond
		h.router.Queue(ev)
		h.frame()
	}
	if a.settings == nil || a.settings.keyboard {
		t.Fatalf("left-edge swipe did not return to Settings: settings=%v keyboard=%v", a.settings != nil, a.settings != nil && a.settings.keyboard)
	}
}

func TestKeyboardSettingsZeroVerticalShiftAcrossTabsAndPresets(t *testing.T) {
	for _, size := range []image.Point{{390, 844}, {844, 390}, {834, 1194}} {
		a := testApp(t)
		a.openSettings()
		a.settings.keyboard = true
		h := &appHarness{root: el.Root(a), size: size}
		h.frame()

		h.click(t, "Edit key bar", semantic.Button)

		h.click(t, "Layout options", semantic.Button)
		baseProfile := h.control(t, "Keyboard profile desktop", semantic.Button)
		baseMainTab := h.control(t, "Edit keyboard layer main", semantic.Button)
		basePreview := h.control(t, "Keyboard arrangement grid", semantic.Unknown)

		checkSteady := func(step string) {
			t.Helper()
			if got := h.control(t, "Keyboard profile desktop", semantic.Button); got.Min.Y != baseProfile.Min.Y || got.Dy() != baseProfile.Dy() {
				t.Fatalf("%v/%s shifted profile bar: %v -> %v", size, step, baseProfile, got)
			}
			// Tabs may flex horizontally with the profile's layer set; only
			// their vertical position must stay put.
			if got := h.control(t, "Edit keyboard layer main", semantic.Button); got.Min.Y != baseMainTab.Min.Y || got.Dy() != baseMainTab.Dy() {
				t.Fatalf("%v/%s shifted layer tabs: %v -> %v", size, step, baseMainTab, got)
			}
			if got := h.control(t, "Keyboard arrangement grid", semantic.Unknown); got.Min.Y != basePreview.Min.Y {
				t.Fatalf("%v/%s shifted preview bar: %v -> %v", size, step, basePreview, got)
			}
		}

		for _, layer := range []string{"extra", "numbers", "symbols", "fn", "more", "main"} {
			h.click(t, "Edit keyboard layer "+layer, semantic.Button)
			checkSteady("layer=" + layer)
		}
		h.click(t, "Preset Compact", semantic.Button)
		checkSteady("preset=Compact")
		h.click(t, "Keyboard profile ssh", semantic.Button)
		checkSteady("profile=ssh")
		h.click(t, "Preset Vim / Tmux", semantic.Button)
		checkSteady("preset=Vim/Tmux")
		h.click(t, "Edit keyboard layer fn", semantic.Button)
		checkSteady("ssh/layer=fn")
	}
}

func TestKeyBarModesPersist(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	a.settings.keyboard = true
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()
	for _, choice := range []struct{ label, mode string }{{"Fixed", "fixed"}, {"Auto-hide", "auto"}, {"Floating", ""}} {
		h.click(t, "Key bar "+choice.label, semantic.Button)
		if got := store.OpenAt(a.store.Directory()).Preferences().KeyBarMode; got != choice.mode {
			t.Fatalf("selected %s, got %q", choice.label, got)
		}
	}
}
