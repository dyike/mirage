//go:build linux && !android

package credentials

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// secret-tool delegates storage and unlock prompts to the user's Secret Service
// (GNOME Keyring, KeePassXC, etc.). Secrets are sent over stdin, never argv.
type linuxVault struct{}

func New() Vault { return linuxVault{} }

func (linuxVault) run(input string, args ...string) ([]byte, error) {
	path, err := exec.LookPath("secret-tool")
	if err != nil {
		return nil, fmt.Errorf("password storage requires secret-tool (libsecret) and a running desktop keyring")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		// libsecret's CLI reports no matching item as status 1 without a
		// diagnostic. Deleting an already-removed credential is successful.
		if args[0] == "clear" && errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && len(exitErr.Stderr) == 0 && ctx.Err() == nil {
			return nil, nil
		}
		// Do not expose subprocess output, which could include secret data.
		return nil, fmt.Errorf("desktop keyring operation failed; check that the keyring is available and unlocked: %w", err)
	}
	return out, nil
}

func linuxAttributes(id string) []string {
	return []string{"application", "com.dyike.mirage", "connection", fmt.Sprintf("%x", sha256.Sum256([]byte(id)))}
}

func (v linuxVault) Set(id, password string) error {
	// Encode to preserve empty passwords, embedded NULs and trailing newlines
	// through the CLI. This is framing, not encryption; the keyring protects it.
	_, err := v.run("v1:"+base64.StdEncoding.EncodeToString([]byte(password)), append([]string{"store", "--label=Mirage connection password"}, linuxAttributes(id)...)...)
	return err
}

func (v linuxVault) Get(id string) (string, error) {
	out, err := v.run("", append([]string{"lookup"}, linuxAttributes(id)...)...)
	if err != nil {
		return "", err
	}
	encoded := strings.TrimSuffix(string(out), "\n")
	if !strings.HasPrefix(encoded, "v1:") {
		return "", fmt.Errorf("invalid Mirage keyring credential format")
	}
	plain, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, "v1:"))
	if err != nil {
		return "", fmt.Errorf("invalid Mirage keyring credential encoding")
	}
	defer clear(plain)
	return string(plain), nil
}

func (v linuxVault) Delete(id string) error {
	_, err := v.run("", append([]string{"clear"}, linuxAttributes(id)...)...)
	return err
}
