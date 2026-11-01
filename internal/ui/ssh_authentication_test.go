package ui

import (
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestSSHAuthenticationSelectionAndPersistence(t *testing.T) {
	a := testApp(t)
	dir := t.TempDir()
	a.store = store.OpenAt(dir)
	a.openEditor(connection.Profile{Proto: connection.ProtocolSSH, Host: "server.example.com", User: "remote-user", SSHKeyFile: "/old/key"})
	h := &appHarness{root: el.Root(a)}
	h.frame()
	e := a.editor
	if e.c.SSHAuthMethod() != connection.SSHAuthPrivateKey {
		t.Fatal("legacy private key method lost")
	}
	e.password = "old-key-passphrase"
	h.click(t, "Authentication: Kerberos", semantic.Button)
	if e.password != "" {
		t.Fatal("old authentication secret retained")
	}
	e.c.KerberosPrincipal = "alice@EXAMPLE.COM"
	e.c.KerberosHost = "server.example.com"
	e.c.KerberosConfig = "[libdefaults]\n default_realm = EXAMPLE.COM\n[realms]\n EXAMPLE.COM = {\n kdc = kdc.example.com\n }\n"
	h.frame()
	if output := os.Getenv("MIRAGE_TEST_SCREENSHOTS"); output != "" {
		f, err := os.Create(filepath.Join(output, "ssh-kerberos-config.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, snapshotHarness(t, h)); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	e.save(false)
	if a.editor != nil {
		t.Fatal(e.err)
	}
	saved := store.OpenAt(dir).List()[0]
	if saved.SSHAuthMethod() != connection.SSHAuthKerberos || saved.KerberosConfig != e.c.KerberosConfig || saved.KerberosPrincipal != e.c.KerberosPrincipal {
		t.Fatal("Kerberos settings not saved")
	}
	a.openEditor(saved)
	h.frame()
	h.control(t, "Authentication: Kerberos", semantic.Button)
	h.click(t, "Authentication: Password", semantic.Button)
	a.editor.save(false)
	if a.editor != nil {
		t.Fatal(a.editor.err)
	}
	if a.store.List()[0].SSHAuthMethod() != connection.SSHAuthPassword {
		t.Fatal("old private key overrode explicit password")
	}
}
