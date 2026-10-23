//go:build android

// vaultcheck is an isolated Android test APK. Launch twice (force-stop between
// launches) to check persistence across process restarts. Results are written
// to files/result.txt in com.dyike.mirage.vaultcheck, never the user's app.
package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"github.com/dyike/keel/gio/app"
	"github.com/dyike/mirage/internal/credentials"
)

const account = "vaultcheck/primary"
const password = "synthetic-密码-🔐\x00-test"

func main() {
	dir, err := app.DataDir()
	if err != nil {
		panic(err)
	}
	result := "PASS: "
	phase, err := check(dir)
	if err != nil {
		result = "FAIL: " + err.Error()
	} else {
		result += phase
	}
	if err := os.WriteFile(filepath.Join(dir, "result.txt"), []byte(result), 0o600); err != nil {
		panic(err)
	}
	fmt.Println(result)
	app.Main()
}

func check(dir string) (string, error) {
	v := credentials.New()
	phase := filepath.Join(dir, "restart-pending")
	if _, err := os.Stat(phase); os.IsNotExist(err) {
		if err := v.Set(account, password); err != nil {
			return "", err
		}
		if got, err := v.Get(account); err != nil || got != password {
			return "", fmt.Errorf("initial round trip failed: %v", err)
		}
		return "saved; restart to verify persistence", os.WriteFile(phase, []byte("pending"), 0o600)
	}
	if got, err := v.Get(account); err != nil || got != password {
		return "", fmt.Errorf("restart read failed: %v", err)
	}
	cipherPath := func(id string) string {
		return filepath.Join(dir, "..", "no_backup", "mirage-credentials", fmt.Sprintf("%x.credential", sha256.Sum256([]byte(id))))
	}
	original, err := os.ReadFile(cipherPath(account))
	if err != nil {
		return "", err
	}
	if bytes.Contains(original, []byte(password)) {
		return "", fmt.Errorf("plaintext in password file")
	}
	if err := v.Set(account, password); err != nil {
		return "", err
	}
	fresh, err := os.ReadFile(cipherPath(account))
	if err != nil {
		return "", err
	}
	if bytes.Equal(original, fresh) {
		return "", fmt.Errorf("encryption nonce was reused")
	}
	if err := os.WriteFile(cipherPath("other"), fresh, 0o600); err != nil {
		return "", err
	}
	if _, err := v.Get("other"); err == nil {
		return "", fmt.Errorf("swapped password accepted")
	}
	fresh[len(fresh)-1] ^= 1
	if err := os.WriteFile(cipherPath(account), fresh, 0o600); err != nil {
		return "", err
	}
	if _, err := v.Get(account); err == nil {
		return "", fmt.Errorf("tampered password accepted")
	}
	if err := v.Set(account, "updated"); err != nil {
		return "", err
	}
	if got, err := credentials.New().Get(account); err != nil || got != "updated" {
		return "", fmt.Errorf("password update failed: %v", err)
	}
	if err := v.Set("empty", ""); err != nil {
		return "", err
	}
	if got, err := v.Get("empty"); err != nil || got != "" {
		return "", fmt.Errorf("empty password failed: %v", err)
	}
	for _, id := range []string{account, "other", "empty", "missing"} {
		if err := v.Delete(id); err != nil {
			return "", err
		}
		if _, err := v.Get(id); err == nil {
			return "", fmt.Errorf("deleted password still readable")
		}
	}
	if err := os.Remove(phase); err != nil {
		return "", err
	}
	return "restart, Unicode/NUL, update, random nonce, tamper/swap rejection, deletion", nil
}
