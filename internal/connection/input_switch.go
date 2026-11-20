package connection

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseInputSwitchShortcut validates a user-entered chord. Preserve key order:
// the input sender presses left to right and releases right to left.
func ParseInputSwitchShortcut(text string) (string, error) {
	if len(text) > 128 {
		return "", fmt.Errorf("Shortcut is too long.")
	}
	parts := strings.Split(strings.ToLower(strings.TrimSpace(text)), "+")
	if len(parts) > 5 {
		return "", fmt.Errorf("Use up to four modifiers and one key.")
	}
	seen := make(map[string]bool)
	for i, part := range parts {
		part = strings.TrimSpace(part)
		switch part {
		case "control", "ctrl", "⌃":
			part = "ctrl"
		case "option", "alt", "⌥":
			part = "alt"
		case "win", "windows", "super", "cmd", "command", "⌘":
			part = "super"
		case "shift", "⇧":
			part = "shift"
		case "right option", "right alt", "right_alt":
			part = "right_alt"
		case "right command", "right cmd", "right_super":
			part = "right_super"
		case "space", "spacebar":
			part = "space"
		case "caps lock", "capslock", "caps_lock":
			part = "caps_lock"
		case "esc", "escape":
			part = "escape"
		case "return", "enter":
			part = "enter"
		case "tab", "backspace":
		default:
			letterOrDigit := len(part) == 1 && (part[0] >= 'a' && part[0] <= 'z' || part[0] >= '0' && part[0] <= '9')
			function := false
			if strings.HasPrefix(part, "f") {
				n, err := strconv.Atoi(part[1:])
				function = err == nil && n >= 1 && n <= 12
				if function {
					part = fmt.Sprintf("f%d", n)
				}
			}
			if !letterOrDigit && !function {
				return "", fmt.Errorf("Use Ctrl, Alt, Shift, Win/Cmd, Space, Caps Lock, Tab, Enter, Escape, Backspace, A–Z, 0–9 or F1–F12.")
			}
		}
		modifier := part == "ctrl" || part == "alt" || part == "shift" || part == "super" || part == "right_alt" || part == "right_super"
		if seen[part] || !modifier && i != len(parts)-1 {
			return "", fmt.Errorf("Put modifiers first, then one key; do not repeat keys.")
		}
		seen[part], parts[i] = true, part
	}
	return "custom:" + strings.Join(parts, "+"), nil
}

// InputSwitchChord returns only supported keys; corrupt stored custom values
// must never turn into a partially sent shortcut or leave a modifier held.
func InputSwitchChord(key string) []string {
	switch key {
	case InputSwitchCtrlSpace:
		return []string{"ctrl", "space"}
	case InputSwitchSuperSpace:
		return []string{"super", "space"}
	case InputSwitchCapsLock:
		return []string{"caps_lock"}
	case InputSwitchShift:
		return []string{"shift"}
	case InputSwitchAltShift:
		return []string{"alt", "shift"}
	case InputSwitchCtrlShift:
		return []string{"ctrl", "shift"}
	case InputSwitchCtrlAltSpace:
		return []string{"ctrl", "alt", "space"}
	case InputSwitchSuperShiftSpace:
		return []string{"super", "shift", "space"}
	}
	if !strings.HasPrefix(key, "custom:") {
		return nil
	}
	text := strings.TrimPrefix(key, "custom:")
	normalized, err := ParseInputSwitchShortcut(text)
	if err != nil || normalized != key {
		return nil
	}
	return strings.Split(text, "+")
}
