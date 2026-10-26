package credentials

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func testEncryptedVault(t *testing.T) *encryptedVault {
	t.Helper()
	block, err := aes.NewCipher(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	return &encryptedVault{
		directory: func() (string, error) { return dir, nil },
		crypt: func(encrypt bool, id string, data []byte) ([]byte, error) {
			if encrypt {
				return aead.Seal(nil, nil, data, []byte(id)), nil
			}
			return aead.Open(nil, nil, data, []byte(id))
		},
	}
}

func TestEncryptedVaultPersistenceAndAccountIsolation(t *testing.T) {
	v := testEncryptedVault(t)
	id, password := "../../outside", "synthetic-密码-🔐\x00-secret"
	if err := v.Set(id, password); err != nil {
		t.Fatal(err)
	}
	path, _ := v.path(id)
	dir, _ := v.directory()
	if filepath.Dir(path) != dir {
		t.Fatal("connection identifier escaped private storage")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(password)) {
		t.Fatal("password stored as plaintext")
	}
	// Windows reports synthesized POSIX bits; access is controlled by ACLs.
	if stat, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && stat.Mode().Perm() != 0o600 {
		t.Fatal("password file is not private")
	}
	reopened := &encryptedVault{directory: v.directory, crypt: v.crypt}
	if got, err := reopened.Get(id); err != nil || got != password {
		t.Fatalf("reopen failed: %v", err)
	}
	other, _ := v.path("other")
	if err := os.WriteFile(other, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Get("other"); err == nil {
		t.Fatal("swapped credentials accepted")
	}
	data[len(data)-1] ^= 1
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Get(id); err == nil {
		t.Fatal("corrupted credentials accepted")
	}
	if err := v.Set(id, "replacement"); err != nil {
		t.Fatal(err)
	}
	if got, err := reopened.Get(id); err != nil || got != "replacement" {
		t.Fatalf("update failed: %v", err)
	}
	for range 2 {
		if err := reopened.Delete(id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := v.Get(id); !os.IsNotExist(err) {
		t.Fatalf("deleted credential still exists: %v", err)
	}
}

func TestEncryptedVaultFailedWritePreservesPassword(t *testing.T) {
	v := testEncryptedVault(t)
	if err := v.Set("account", "original"); err != nil {
		t.Fatal(err)
	}
	crypt := v.crypt
	v.crypt = func(bool, string, []byte) ([]byte, error) { return nil, errors.New("keystore unavailable") }
	if err := v.Set("account", "replacement"); err == nil {
		t.Fatal("encryption failure was ignored")
	}
	v.crypt = crypt
	if got, err := v.Get("account"); err != nil || got != "original" {
		t.Fatalf("failed write destroyed saved password: %v", err)
	}
	dir, _ := v.directory()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("failed write left temporary files: %v", err)
	}
	v.directory = func() (string, error) { return "", errors.New("private directory unavailable") }
	if err := v.Set("account", "replacement"); err == nil {
		t.Fatal("private storage failure was ignored")
	}
}
