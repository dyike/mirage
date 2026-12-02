package store

import (
	"image"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/dyike/mirage/internal/connection"
)

func TestStorePersistsConnectionsAndPreferences(t *testing.T) {
	directory := t.TempDir()
	store := OpenAt(directory)
	if got := store.Preferences(); !reflect.DeepEqual(got, Preferences{View: "grid", Quality: connection.QualityAuto, Clipboard: true}) {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	profile, err := store.Put(connection.Profile{Name: "Studio", Host: "studio.local:5900", User: "tester", Proto: connection.ProtocolMac, Quality: connection.QualityClear, VideoPreset: connection.VideoHigh, Clip: true, Favorite: true})
	if err != nil {
		t.Fatal(err)
	}
	if profile.ID == "" {
		t.Fatal("new connection has no ID")
	}
	preferences := Preferences{View: "list", Quality: connection.QualitySmooth, VideoPreset: connection.VideoBalanced, Clipboard: false, SidebarCollapsed: true}
	if err := store.SetPreferences(preferences); err != nil {
		t.Fatal(err)
	}
	store.Touch(profile.ID)
	reloaded := OpenAt(directory)
	saved, ok := reloaded.Get(profile.ID)
	if !ok || saved.Name != profile.Name || saved.VideoPreset != profile.VideoPreset || saved.LastUsed.IsZero() {
		t.Fatalf("connection did not survive reload: %+v", saved)
	}
	if reloaded.Directory() != directory || !reflect.DeepEqual(reloaded.Preferences(), preferences) {
		t.Fatal("preferences or storage directory changed")
	}
	listed := reloaded.List()
	listed[0].Host = "changed.local"
	if saved, _ := reloaded.Get(profile.ID); saved.Host != profile.Host {
		t.Fatal("List exposed the store's mutable connection slice")
	}
}

func TestStoreFailedWritesKeepPreviousState(t *testing.T) {
	store := OpenAt(t.TempDir())
	profile, err := store.Put(connection.Profile{Host: "original.local", Proto: connection.ProtocolVNC})
	if err != nil {
		t.Fatal(err)
	}
	preferences := store.Preferences()
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	store.dir = blocked
	changed := profile
	changed.Host = "changed.local"
	if _, err := store.Put(changed); err == nil {
		t.Fatal("write unexpectedly succeeded")
	}
	if err := store.Delete(profile.ID); err == nil {
		t.Fatal("delete unexpectedly succeeded")
	}
	if err := store.SetPreferences(Preferences{View: "list"}); err == nil {
		t.Fatal("preferences write unexpectedly succeeded")
	}
	if got, ok := store.Get(profile.ID); !ok || got != profile {
		t.Fatal("failed write changed connection state")
	}
	if !reflect.DeepEqual(store.Preferences(), preferences) {
		t.Fatal("failed write changed preferences")
	}
}

func TestStoreThumbnailAndRecentOrder(t *testing.T) {
	store := OpenAt(t.TempDir())
	older, err := store.Put(connection.Profile{Host: "older.local", LastUsed: time.Unix(10, 0)})
	if err != nil {
		t.Fatal(err)
	}
	newer, err := store.Put(connection.Profile{Host: "newer.local", LastUsed: time.Unix(20, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if got := store.List(); !reflect.DeepEqual(got, []connection.Profile{newer, older}) {
		t.Fatalf("unexpected recent order: %+v", got)
	}
	store.SaveThumbnail(older.ID, image.NewRGBA(image.Rect(0, 0, 160, 90)))
	reloaded := OpenAt(store.Directory())
	if thumbnail := reloaded.Thumbnail(older.ID); thumbnail == nil || thumbnail.Bounds().Size() != image.Pt(480, 270) {
		t.Fatal("thumbnail did not survive reload")
	}
	if err := reloaded.Delete(older.ID); err != nil {
		t.Fatal(err)
	}
	if reloaded.Thumbnail(older.ID) != nil {
		t.Fatal("delete left a thumbnail behind")
	}
}

func TestStoreRestoresSSHSessionIdentity(t *testing.T) {
	dir := t.TempDir()
	s := OpenAt(dir)
	p, err := s.Put(connection.Profile{Proto: connection.ProtocolSSH, Host: "server", User: "tester", SSHKeepSession: true, SSHNewSession: true, SSHSession: "mirage-work"})
	if err != nil {
		t.Fatal(err)
	}
	restored, ok := OpenAt(dir).Get(p.ID)
	if !ok || !restored.SSHKeepSession || !restored.SSHNewSession || restored.SSHSession != p.SSHSession {
		t.Fatal("persistent session lost on application restart")
	}
}

func TestKeyboardLayoutPreferenceOwnershipAndReload(t *testing.T) {
	dir := t.TempDir()
	s := OpenAt(dir)
	p := s.Preferences()
	p.KeyboardCustom = true
	p.KeyboardKeys = []string{"ctrl", "input-source", "left"}
	if err := s.SetPreferences(p); err != nil {
		t.Fatal(err)
	}
	p.KeyboardKeys[0] = "escape"
	copy := s.Preferences()
	copy.KeyboardKeys[1] = "tab"
	want := []string{"ctrl", "input-source", "left"}
	if !reflect.DeepEqual(s.Preferences().KeyboardKeys, want) {
		t.Fatal("unsaved editing mutated store")
	}
	loaded := OpenAt(dir).Preferences()
	if !loaded.KeyboardCustom || !reflect.DeepEqual(loaded.KeyboardKeys, want) {
		t.Fatalf("layout not persisted: %+v", loaded)
	}
	p.KeyboardKeys = nil
	if err := s.SetPreferences(p); err != nil {
		t.Fatal(err)
	}
	if loaded = OpenAt(dir).Preferences(); !loaded.KeyboardCustom || len(loaded.KeyboardKeys) != 0 {
		t.Fatal("empty custom layout reverted to defaults")
	}
	p.SSHKeyboardCustom = true
	p.SSHKeyboardKeys = []string{"escape", "ctrl", "char-7c"}
	if err := s.SetPreferences(p); err != nil {
		t.Fatal(err)
	}
	p.SSHKeyboardKeys[0] = "tab"
	if got := OpenAt(dir).Preferences(); !got.SSHKeyboardCustom || !reflect.DeepEqual(got.SSHKeyboardKeys, []string{"escape", "ctrl", "char-7c"}) {
		t.Fatalf("SSH layout leaked or failed to persist: %+v", got)
	}
}

func TestKeyboardLayersOwnershipAndReload(t *testing.T) {
	s := OpenAt(t.TempDir())
	p := s.Preferences()
	p.KeyboardLayers = map[string][]string{"extra": {"char-31", "numbers", "ctrl"}, "numbers": {}}
	if err := s.SetPreferences(p); err != nil {
		t.Fatal(err)
	}
	p.KeyboardLayers["extra"][0] = "escape"
	delete(p.KeyboardLayers, "numbers")
	draft := s.Preferences()
	draft.KeyboardLayers["extra"][1] = "tab"
	delete(draft.KeyboardLayers, "numbers")
	for _, saved := range []Preferences{s.Preferences(), OpenAt(s.Directory()).Preferences()} {
		if !reflect.DeepEqual(saved.KeyboardLayers["extra"], []string{"char-31", "numbers", "ctrl"}) {
			t.Fatal("layer changes leaked or failed to persist")
		}
		if empty, ok := saved.KeyboardLayers["numbers"]; !ok || len(empty) != 0 {
			t.Fatal("explicit empty layer lost")
		}
	}
}
