package ui

import (
	"runtime"
	"strings"

	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/mirage/internal/terminalemoji"
)

type terminalEmojiKey struct {
	text                string
	size, width, height int
}

// Accessed on the UI thread. Bound the cache because terminal output is unbounded.
var terminalEmojiImages = map[terminalEmojiKey]paint.ImageOp{}

func terminalHasEmoji(s string) bool {
	if strings.ContainsRune(s, '\ufe0e') {
		return false
	}
	for _, r := range s {
		if r >= 0x1f000 && r <= 0x1faff || r == '\ufe0f' || r == '\u20e3' ||
			r == 0x231a || r == 0x231b || r >= 0x23e9 && r <= 0x23ec ||
			r == 0x23f0 || r == 0x23f3 || r == 0x2614 || r == 0x2615 ||
			r >= 0x2648 && r <= 0x2653 || r == 0x267f || r == 0x2693 ||
			r == 0x26a1 || r == 0x26aa || r == 0x26ab || r == 0x26bd || r == 0x26be ||
			r == 0x26c4 || r == 0x26c5 || r == 0x26ce || r == 0x26d4 ||
			r == 0x26ea || r == 0x26f2 || r == 0x26f3 || r == 0x26f5 ||
			r == 0x26fa || r == 0x26fd || r == 0x2705 || r == 0x270a || r == 0x270b ||
			r == 0x2728 || r == 0x274c || r == 0x274e || r >= 0x2753 && r <= 0x2755 ||
			r == 0x2757 || r >= 0x2795 && r <= 0x2797 || r == 0x27b0 || r == 0x27bf {
			return true
		}
	}
	return false
}

func paintTerminalEmoji(g core.C, text string, size unit.Sp, width, height int) bool {
	if (runtime.GOOS != "android" && runtime.GOOS != "ios" && runtime.GOOS != "darwin") || !terminalHasEmoji(text) {
		return false
	}
	key := terminalEmojiKey{text, g.Sp(size), width, height}
	img, ok := terminalEmojiImages[key]
	if !ok {
		bitmap := terminalemoji.Render(text, key.size, width, height)
		if bitmap == nil {
			return false
		}
		img = paint.NewImageOp(bitmap)
		if len(terminalEmojiImages) >= 256 {
			clear(terminalEmojiImages)
		}
		terminalEmojiImages[key] = img
	}
	img.Add(g.Ops)
	paint.PaintOp{}.Add(g.Ops)
	return true
}
