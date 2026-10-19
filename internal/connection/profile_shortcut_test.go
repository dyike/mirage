package connection

import "testing"

func TestShortcutKey(t *testing.T) {
	for _, c := range []struct {
		proto, shortcut, want string
	}{
		{ProtocolMac, "", ShortcutCommand},
		{ProtocolVNC, "", ShortcutControl},
		{ProtocolVNC, ShortcutCommand, ShortcutCommand},
		{ProtocolMac, ShortcutControl, ShortcutControl},
		{ProtocolVNC, "bogus", ShortcutControl},
	} {
		if got := (Profile{Proto: c.proto, Shortcut: c.shortcut}).ShortcutKey(); got != c.want {
			t.Errorf("%s/%q: %s, want %s", c.proto, c.shortcut, got, c.want)
		}
	}
}
