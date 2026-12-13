package ui

import (
	"testing"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/semantic"
)

func TestDesktopSettingsShortcutAndClose(t *testing.T) {
	for _, desktop := range []bool{true, false} {
		a := testApp(t)
		a.desktop = desktop
		h := &appHarness{root: a.WindowContent()}
		h.frame()
		h.router.Queue(key.Event{Name: ",", Modifiers: key.ModShortcut, State: key.Press})
		h.frame()
		if (a.settings != nil) != desktop {
			t.Fatalf("settings shortcut scope: desktop=%v settings=%v", desktop, a.settings != nil)
		}
		if !desktop {
			continue
		}
		before := a.store.Preferences().Clipboard
		a.settings.clip.SetValue(!before)
		h.click(t, "Close settings", semantic.Button)
		if a.settings != nil || a.store.Preferences().Clipboard != before {
			t.Fatal("X did not cancel unsaved settings")
		}
	}
}

func TestRemoteSettingsShortcutStaysLocal(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	s.screen.textEvents = false
	h.root = s.a.WindowContent()
	s.screen.focusKeyboard()
	h.frame()
	input := s.screen.input.(*recordedInput)
	input.q = nil
	h.router.Queue(key.Event{Name: ",", Modifiers: key.ModShortcut, State: key.Press}, key.Event{Name: ",", Modifiers: key.ModShortcut, State: key.Release})
	h.frame()
	if s.a.settings == nil || len(input.q) != 0 {
		t.Fatalf("settings shortcut leaked into remote: open=%v input=%+v", s.a.settings != nil, input.q)
	}
	h.click(t, "Close settings", semantic.Button)
	h.frame()
	if h.router.Source().Focused(s.screen) {
		t.Fatal("closing local settings stole keyboard focus for the remote canvas")
	}
}

func TestFocusedSSHSettingsShortcut(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	s, m, _ := sshTabModel(t, a, "Shell", "host")
	h := &appHarness{root: a.WindowContent()}
	h.frame()
	for i := range 2 {
		if !h.router.Source().Focused(s.terminalView) {
			t.Fatalf("terminal not focused pass=%d requested=%v", i, s.terminalView.focusRequested)
		}
		h.router.Queue(key.Event{Name: ",", Modifiers: key.ModShortcut, State: key.Press}, key.Event{Name: ",", Modifiers: key.ModShortcut, State: key.Release})
		h.frame()
		if a.settings == nil || len(m.keys) != 0 || len(m.text) != 0 {
			t.Fatal("settings shortcut was not handled locally")
		}
		h.click(t, "Close settings", semantic.Button)
		h.frame()
	}
}
