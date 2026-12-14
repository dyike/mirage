//go:build linux && !android

package credentials

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func TestLinuxVaultUnavailableReportsActionableError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	v := New()
	if v == nil {
		t.Fatal("Linux must expose remember-password support")
	}
	if err := v.Set("test", "synthetic"); err == nil {
		t.Fatal("missing secret-tool must not silently save")
	}
}

func TestLinuxSystemKeyring(t *testing.T) {
	if os.Getenv("MIRAGE_TEST_KEYRING") != "1" {
		t.Skip("opt-in real desktop keyring check")
	}
	id := fmt.Sprintf("mirage-test-%d", time.Now().UnixNano())
	v := New()
	t.Cleanup(func() {
		if err := v.Delete(id); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	for _, password := range []string{"synthetic-密码-🔐\x00\n", "", "updated"} {
		if err := v.Set(id, password); err != nil {
			t.Fatal(err)
		}
		got, err := New().Get(id)
		if err != nil || got != password {
			t.Fatalf("keyring round trip failed: %v", err)
		}
	}
	if err := v.Delete(id); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Get(id); err == nil {
		t.Fatal("deleted credential still exists")
	}
}
