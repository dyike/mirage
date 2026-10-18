package ui

import (
	"testing"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

func TestNewUsesInjectedDependenciesWithoutStartingIO(t *testing.T) {
	storage := store.OpenAt(t.TempDir())
	vault := memoryVault{}
	app := New(Options{Host: "studio.local:5900", User: "tester", Password: "synthetic-password"}, storage, vault)
	defer app.Close()
	if app.store != storage || app.scanning || app.scanCancel != nil || app.sess != nil {
		t.Fatal("UI constructor replaced dependencies or started external IO")
	}
	if app.editor == nil || app.editor.c.Host != "studio.local:5900" || app.editor.c.Proto != connection.ProtocolMac || app.editor.password != "synthetic-password" {
		t.Fatal("command-line prefill changed")
	}
	if err := app.vault.Set("injected", "synthetic-value"); err != nil {
		t.Fatal(err)
	}
	if vault["injected"] != "synthetic-value" {
		t.Fatal("UI did not use the injected credential vault")
	}
	if len(storage.List()) != 0 {
		t.Fatal("opening a prefilled editor persisted a connection")
	}
}
