package ssh

import (
	"fmt"
)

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
