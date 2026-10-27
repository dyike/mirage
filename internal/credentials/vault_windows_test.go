package credentials

import (
	"crypto/rand"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestWindowsCredentialPersistence(t *testing.T) {
	id := fmt.Sprintf("test-%x", rand.Text())
	v := New()
	t.Cleanup(func() {
		if err := v.Delete(id); err != nil {
			t.Error(err)
		}
	})
	if _, err := v.Get(id); !os.IsNotExist(err) {
		t.Fatalf("missing credential: %v", err)
	}
	for _, password := range []string{"synthetic-密码-🔐\x00-secret", "updated", ""} {
		if err := v.Set(id, password); err != nil {
			t.Fatal(err)
		}
		if got, err := New().Get(id); err != nil || got != password {
			t.Fatalf("credential did not persist: %v", err)
		}
	}
	if err := v.Set(id, "preserved"); err != nil {
		t.Fatal(err)
	}
	if err := v.Set(id, strings.Repeat("x", 5121)); err == nil {
		t.Fatal("oversized credential accepted")
	}
	if got, err := v.Get(id); err != nil || got != "preserved" {
		t.Fatalf("failed write changed password: %v", err)
	}
	for range 2 {
		if err := v.Delete(id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := v.Get(id); !os.IsNotExist(err) {
		t.Fatalf("credential survived deletion: %v", err)
	}
}
