package ui

import "testing"

func TestTerminalEmojiClusters(t *testing.T) {
	for _, s := range []string{"😀", "👩‍💻", "👍🏽", "🇨🇳", "❤️", "1️⃣", "✅"} {
		if !terminalHasEmoji(s) {
			t.Errorf("missing emoji %q", s)
		}
	}
	for _, s := range []string{"❯", "➜", "←", "中文", "，", "A", "♥︎"} {
		if terminalHasEmoji(s) {
			t.Errorf("text routed to emoji: %q", s)
		}
	}
}
