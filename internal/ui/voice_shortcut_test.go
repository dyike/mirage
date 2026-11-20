package ui

import (
	"reflect"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
	"github.com/dyike/mirage/internal/store"
)

func TestMacVoiceShortcutButton(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.conn = connection.Profile{Proto: connection.ProtocolMac, VoiceShortcut: "Right Option+V"}
	s.client = &session.Client{} // no microphone extension or SSH audio route
	h.frame()
	h.click(t, "Remote voice input: Right Option+V", semantic.Button)
	want := []inputEvent{{isKey: true, sym: 0xffea, down: true}, {isKey: true, sym: 'v', down: true}, {isKey: true, sym: 'v'}, {isKey: true, sym: 0xffea}}
	if got := s.screen.input.(*recordedInput).q; !reflect.DeepEqual(got, want) {
		t.Fatalf("remote key events: %+v", got)
	}
	s.conn.VoiceShortcut = ""
	_, _, click := s.microphoneAction()
	if click != nil {
		t.Fatal("blank shortcut should restore normal microphone routing")
	}
}

func TestVoiceShortcutSavedPerMac(t *testing.T) {
	a := testApp(t)
	a.openEditor(connection.Profile{Proto: connection.ProtocolMac, Host: "mac.test", User: "alice", VoiceShortcut: "not-a-shortcut"})
	a.editor.save(false)
	if a.editor == nil || a.editor.err == "" || len(a.store.List()) != 0 {
		t.Fatal("invalid shortcut saved")
	}
	a.editor.c.VoiceShortcut = "  right cmd  "
	a.editor.save(false)
	saved := store.OpenAt(a.store.Directory()).List()
	if len(saved) != 1 || saved[0].VoiceShortcut != "Right Cmd" {
		t.Fatalf("shortcut did not survive reload: %+v", saved)
	}
}
