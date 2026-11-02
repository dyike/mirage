package ssh

import (
	"fmt"
	"strings"
)

// Add common macOS package paths without hiding the user's configured PATH.
const tmuxPath = `PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:$HOME/.nix-profile/bin"; export PATH; `

func ValidateSessionName(name string) error {
	if len(name) == 0 || len(name) > 64 {
		return fmt.Errorf("Session name must contain 1–64 letters, digits, underscores or hyphens")
	}
	for _, c := range name {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' {
			continue
		}
		return fmt.Errorf("Session name may only contain letters, digits, underscores or hyphens")
	}
	return nil
}

// -A attaches when the named session exists. Do not use -D: reconnecting must
// not disconnect another device already attached to this user's session.
func persistentSessionCommand(name string) string {
	return tmuxCommand("exec tmux new-session -A -s '" + name + "'")
}

// SSH executes commands through the account's shell, which may be fish/csh.
// Keep PATH setup and quoting inside a known POSIX shell.
func tmuxCommand(command string) string {
	return "sh -c '" + strings.ReplaceAll(tmuxPath+command, "'", "'\"'\"'") + "'"
}
