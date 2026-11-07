package ui

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

type memoryVault map[string]string

func (vault memoryVault) Get(id string) (string, error) {
	value, ok := vault[id]
	if !ok {
		return "", errors.New("missing password")
	}
	return value, nil
}
func (vault memoryVault) Set(id, password string) error { vault[id] = password; return nil }
func (vault memoryVault) Delete(id string) error        { delete(vault, id); return nil }

func testApp(t *testing.T) *App {
	t.Helper()
	a := &App{store: store.OpenAt(t.TempDir()), vault: memoryVault{}}
	a.lib = &library{a: a}
	return a
}

func TestEditorKeepsPasswordsInVault(t *testing.T) {
	a := testApp(t)
	a.openEditor(connection.Profile{})
	editor := a.editor
	editor.c.Host, editor.c.User = "studio.local", "tester"
	editor.password = "a-secret-not-for-json"
	editor.remember.SetValue(true)
	editor.save(false)
	if editor.err != "" || a.editor != nil {
		t.Fatalf("save failed: %s", editor.err)
	}
	connections := a.store.List()
	if len(connections) != 1 || !connections[0].Remember {
		t.Fatalf("saved connections: %+v", connections)
	}
	profile := connections[0]
	if password, _ := a.vault.Get(profile.ID); password != editor.password {
		t.Fatal("password was not saved in vault")
	}
	data, err := os.ReadFile(filepath.Join(a.store.Directory(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(editor.password)) {
		t.Fatal("password leaked into connection JSON")
	}
	a.openEditor(profile)
	a.editor.c.Name = "Renamed Mac"
	a.editor.save(false)
	if password, _ := a.vault.Get(profile.ID); password != editor.password {
		t.Fatal("blank edit erased saved password")
	}
	a.openEditor(a.store.List()[0])
	a.editor.remember.SetValue(false)
	a.editor.save(false)
	if _, err := a.vault.Get(profile.ID); err == nil {
		t.Fatal("turning off remember did not remove password")
	}
}

func TestFailedSaveKeepsEditorAndPreviousRecords(t *testing.T) {
	a := testApp(t)
	profile, err := a.store.Put(connection.Profile{Host: "original.local", Proto: connection.ProtocolVNC})
	if err != nil {
		t.Fatal(err)
	}
	blocked := a.store.Directory()
	if err := os.Rename(blocked, blocked+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.openEditor(profile)
	a.editor.c.Host = "changed.local"
	a.editor.save(false)
	if a.editor == nil || a.editor.err == "" {
		t.Fatal("failed save closed editor or hid error")
	}
	if saved, _ := a.store.Get(profile.ID); saved.Host != "original.local" {
		t.Fatal("failed save changed in-memory record")
	}
	if err := a.store.Delete(profile.ID); err == nil {
		t.Fatal("delete unexpectedly succeeded")
	}
	if _, ok := a.store.Get(profile.ID); !ok {
		t.Fatal("failed delete removed the record")
	}
}

func TestVNCUsernameCanBeEditedAndSaved(t *testing.T) {
	a := testApp(t)
	a.openEditor(connection.Profile{Proto: connection.ProtocolVNC, Host: "vnc.example"})
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	harness.typeIn(t, "Username", "vnc-user")
	a.editor.save(false)
	profiles := a.store.List()
	if len(profiles) != 1 || profiles[0].User != "vnc-user" {
		t.Fatal("VNC username was not saved")
	}
	a.openEditor(profiles[0])
	if a.editor.c.User != "vnc-user" {
		t.Fatal("VNC username was not restored")
	}
	a.editor.c.User = ""
	a.editor.save(false)
	if a.editor != nil || a.store.List()[0].User != "" {
		t.Fatal("password-only VNC must allow an empty username")
	}
}

func TestVNCRetryCanCorrectUsername(t *testing.T) {
	a := testApp(t)
	c, err := a.store.Put(connection.Profile{Host: "vnc.test", Proto: connection.ProtocolVNC, User: "wrong", VNCFingerprint: "saved-pin"})
	if err != nil {
		t.Fatal(err)
	}
	p := &prompt{a: a, c: c}
	a.prompt = p
	harness := &appHarness{root: el.Root(p)}
	harness.frame()
	harness.typeIn(t, "Username", "-corrected")
	if p.c.User == "wrong" {
		t.Fatal("retry cannot edit username")
	}
	if err := p.saveUsername(); err != nil {
		t.Fatal(err)
	}
	saved, _ := a.store.Get(c.ID)
	if saved.User != p.c.User || saved.VNCFingerprint != "saved-pin" {
		t.Fatal("retry lost username or server identity")
	}
	saved.Host = "changed.test"
	if _, err := a.store.Put(saved); err != nil {
		t.Fatal(err)
	}
	p.c.User = "stale-user"
	if err := p.saveUsername(); err == nil {
		t.Fatal("stale retry overwrote changed connection")
	}
}
