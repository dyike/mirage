package ui

import (
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"image"
	"reflect"
	"testing"
)

func scrollDockRow(t *testing.T, h *appHarness, rowName string, dx float32) {
	t.Helper()
	row := h.control(t, rowName, semantic.Unknown)
	h.router.Queue(pointer.Event{
		Kind:     pointer.Scroll,
		Source:   pointer.Mouse,
		Position: f32.Pt(float32(row.Min.X+20), float32(row.Min.Y+row.Dy()/2)),
		Scroll:   f32.Pt(dx, 0),
	})
	h.frame()
}

func TestSSHCommonModifiersAndLocalInput(t *testing.T) {
	a := testApp(t)
	s, m, _ := sshTabModel(t, a, "Shell", "host")
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 600)}
	h.frame()
	for _, label := range []string{"Escape", "Tab", "Control", "Left arrow", "Up arrow", "Keyboard extensions toggle", "Keyboard"} {
		if b := h.control(t, label, semantic.Button); !b.In(image.Rectangle{Max: h.size}) {
			t.Fatalf("%s hidden: %v", label, b)
		}
	}
	h.click(t, "Keyboard", semantic.Button)
	h.click(t, "Control", semantic.Button)
	scrollDockRow(t, h, "Common keys", 500)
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
	scrollDockRow(t, h, "Common keys", 500)
	h.click(t, "Input source", semantic.Button)
	if switched != 1 || len(m.keys) != count {
		t.Fatal("local input switch sent remote key")
	}
	h.click(t, "Alt", semantic.Button)
	h.click(t, "Alt", semantic.Button)
	if !s.terminalView.dockModifierLocked(uv.ModAlt) {
		t.Fatal("double tap did not lock modifier")
	}
	h.click(t, "Alt", semantic.Button)
	if s.terminalView.dockModifiers() != 0 {
		t.Fatal("third tap did not release locked modifier")
	}
}
func TestTerminalShiftedSymbols(t *testing.T) {
	for _, tc := range []struct{ in, out rune }{{'1', '!'}, {92, '|'}, {39, 34}, {'/', '?'}, {'a', 'A'}} {
		if got := terminalDockEvent(tc.in, uv.ModShift); got.Code != tc.out {
			t.Fatalf("%c -> %c, want %c", tc.in, got.Code, tc.out)
		}
	}
}

func TestDockShortcutPreservesLockedCommand(t *testing.T) {
	s, h := keyboardHarness(t)
	h.click(t, "⌘", semantic.Button)
	h.click(t, "⌘", semantic.Button)
	h.click(t, "Keyboard extensions toggle", semantic.Button)
	h.click(t, "⌘C", semantic.Button)
	h.click(t, "Tab", semantic.Button)
	h.click(t, "⌘", semantic.Button)
	want := []inputEvent{
		{isKey: true, sym: rfb.XKSuperL, down: true},
		{isKey: true, sym: 'c', down: true}, {isKey: true, sym: 'c'},
		{isKey: true, sym: rfb.XKTab, down: true}, {isKey: true, sym: rfb.XKTab},
		{isKey: true, sym: rfb.XKSuperL},
	}
	if got := s.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
		t.Fatalf("locked Command across shortcut and Tab: got %+v, want %+v", got, want)
	}
}

func TestKeyboardDockOverhaulShortcutsLockAndSizing(t *testing.T) {
	// 1. SSH: comfortable 42dp keys, SSH symbols in main row, and ^C shortcut.
	a := testApp(t)
	s, m, _ := sshTabModel(t, a, "Shell", "host")
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 600)}
	h.frame()
	if esc := h.control(t, "Escape", semantic.Button); esc.Size() != image.Pt(38, 42) {
		t.Fatalf("Escape should use a 38x42 key on a 390 dp phone, got %v", esc)
	}
	h.click(t, "Keyboard extensions toggle", semantic.Button)
	h.click(t, "Ctrl+C", semantic.Button)
	if len(m.keys) != 1 || m.keys[0].Code != 'c' || m.keys[0].Mod != uv.ModCtrl {
		t.Fatalf("SSH Ctrl+C shortcut = %+v", m.keys)
	}
	// Double-tap Ctrl locks across two keys and unlocks on third tap.
	h.click(t, "Control", semantic.Button)
	h.click(t, "Control", semantic.Button)
	if !s.terminalView.dockModifierLocked(uv.ModCtrl) {
		t.Fatal("double-tap Ctrl did not lock")
	}
	h.router.Queue(key.EditEvent{Text: "a"})
	h.frame()
	h.router.Queue(key.EditEvent{Text: "e"})
	h.frame()
	if len(m.keys) != 3 || m.keys[1].Code != 'a' || m.keys[1].Mod != uv.ModCtrl || m.keys[2].Code != 'e' || m.keys[2].Mod != uv.ModCtrl {
		t.Fatalf("locked Ctrl did not persist across two keys: %+v", m.keys)
	}
	h.click(t, "Control", semantic.Button)
	if s.terminalView.dockModifiers() != 0 {
		t.Fatal("third tap did not unlock Ctrl")
	}

	// 2. Mac: ⌘Space shortcut and double-tap ⌘ lock across two Tabs.
	scr, mh := keyboardHarness(t)
	mh.click(t, "Keyboard extensions toggle", semantic.Button)
	scrollDockRow(t, mh, "Keyboard layer shortcuts", 200)
	mh.click(t, "⌘Space", semantic.Button)
	want := []inputEvent{
		{isKey: true, sym: rfb.XKSuperL, down: true},
		{isKey: true, sym: ' ', down: true},
		{isKey: true, sym: ' '},
		{isKey: true, sym: rfb.XKSuperL},
	}
	if got := scr.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
		t.Fatalf("Mac ⌘Space shortcut = %+v", got)
	}
	scr.input.(*recordedInput).q = nil
	mh.click(t, "⌘", semantic.Button)
	mh.click(t, "⌘", semantic.Button)
	mh.click(t, "Tab", semantic.Button)
	mh.click(t, "Tab", semantic.Button)
	if !scr.locked(rfb.XKSuperL) {
		t.Fatal("locked ⌘ released after Tab")
	}
	mh.click(t, "⌘", semantic.Button)
	if scr.latched(rfb.XKSuperL) || scr.locked(rfb.XKSuperL) {
		t.Fatal("third tap did not release locked ⌘")
	}

	// 3. Windows/RDP: Ctrl+Alt+Del shortcut.
	wa := testApp(t)
	wscr := touchScreen()
	wscr.keyboard = true
	wa.sess = &sessionView{a: wa, conn: connection.Profile{Proto: connection.ProtocolRDP}, screen: wscr}
	wh := &appHarness{root: el.Root(wa), size: image.Pt(600, 600)}
	wh.frame()
	wh.click(t, "Keyboard extensions toggle", semantic.Button)
	scrollDockRow(t, wh, "Keyboard layer shortcuts", 400)
	wh.click(t, "Ctrl+Alt+Del", semantic.Button)
	wantCAD := []inputEvent{
		{isKey: true, sym: rfb.XKControlL, down: true},
		{isKey: true, sym: rfb.XKAltL, down: true},
		{isKey: true, sym: rfb.XKDelete, down: true},
		{isKey: true, sym: rfb.XKDelete},
		{isKey: true, sym: rfb.XKAltL},
		{isKey: true, sym: rfb.XKControlL},
	}
	if got := wscr.input.(*recordedInput).q; !reflect.DeepEqual(got, wantCAD) {
		t.Fatalf("Windows Ctrl+Alt+Del shortcut = %+v", got)
	}
	// A one-shot Ctrl should contribute exactly one press and one release.
	wscr.input.(*recordedInput).q = nil
	wh.click(t, "Control", semantic.Button)
	wh.click(t, "Ctrl+Alt+Del", semantic.Button)
	if got := wscr.input.(*recordedInput).q; !reflect.DeepEqual(got, wantCAD) || wscr.latched(rfb.XKControlL) {
		t.Fatalf("Ctrl+Alt+Del with one-shot Ctrl = %+v, latched=%v", got, wscr.latched(rfb.XKControlL))
	}
}

func TestSSHInputHintExpiresWithoutClearingSessionNotice(t *testing.T) {
	a := testApp(t)
	s, _, _ := sshTabModel(t, a, "Shell", "host")
	h := &appHarness{root: el.Root(a), size: image.Pt(834, 1194)}
	h.frame()
	canvas := func() int { return h.control(t, "Terminal canvas", semantic.Unknown).Dy() }
	full := canvas()
	s.switchDockInput()
	h.frame()
	if canvas() >= full {
		t.Fatal("input hint did not appear")
	}
	h.frameAt(s.inputHintUntil)
	if canvas() != full {
		t.Fatal("expired input hint still occupies terminal space")
	}
	s.switchDockInput()
	s.setNotice("Connection warning", false)
	h.frameAt(s.inputHintUntil)
	if s.notice != "Connection warning" || canvas() >= full {
		t.Fatal("input hint expiry cleared a session warning")
	}
}

func TestIPadDockSpacingAndVerticalInset(t *testing.T) {
	a := testApp(t)
	a.safeBottom = 20
	s, _, _ := sshTabModel(t, a, "Shell", "host")
	h := &appHarness{root: el.Root(a), size: image.Pt(744, 1133)}
	h.frame()

	esc := h.control(t, "Escape", semantic.Button)
	tab := h.control(t, "Tab", semantic.Button)
	if gap := tab.Min.X - esc.Max.X; gap != 2 {
		t.Fatalf("tablet key gap = %d, want 2", gap)
	}
	row := h.control(t, "Common keys", semantic.Unknown)
	if esc.Dy() >= row.Dy() {
		t.Fatalf("key height %d should leave vertical breathing room inside row height %d", esc.Dy(), row.Dy())
	}

	// Safe bottom padding follows safeBottom directly (0 when keyboard opens, >0 when closed).
	a.softwareKeyboardActive = true
	if got := s.dockBottomPadding(); got != 20 {
		t.Fatalf("dockBottomPadding with safeBottom=20 = %v, want 20", got)
	}
	a.safeBottom = 0
	if got := s.dockBottomPadding(); got != 0 {
		t.Fatalf("dockBottomPadding with safeBottom=0 = %v, want 0", got)
	}

	// Custom height presets also keep vertical inset between button and row.
	for _, offset := range []string{"low", "", "high"} {
		prefs := a.store.Preferences()
		prefs.KeyboardBottomOffset = offset
		if err := a.store.SetPreferences(prefs); err != nil {
			t.Fatal(err)
		}
		btn, r := s.dockMetrics(744)
		if btn >= r {
			t.Fatalf("offset %q: button %v should be smaller than row %v", offset, btn, r)
		}
	}
}
