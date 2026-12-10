package ui

import (
	"testing"

	"github.com/dyike/keel/gio/f32"
)

func TestTerminalImageHitTargets(t *testing.T) {
	for _, tc := range []struct {
		label, output string
		cols, x, y    int
		want          string
	}{
		{"linked label wide continuation", "\x1b]8;;file://mac/tmp/a%20b.png\x1b\\查看截图\x1b]8;;\x1b\\", 24, 1, 0, "/tmp/a b.png"},
		{"Codex caption", "• 查看截图 (/tmp/my proof.png)", 40, 3, 0, "/tmp/my proof.png"},
		{"printed path", "see (/tmp/proof.PNG).", 24, 10, 0, "/tmp/proof.PNG"},
		{"Codex wrapped caption", "• 查看截图 (\x1b[32m/tmp/\x1b[m\r\n  \x1b[32mvery-long/proof.png\x1b[m)", 32, 3, 0, "/tmp/very-long/proof.png"},
		{"Codex wrapped path", "• 查看截图 (\x1b[32m/tmp/\x1b[m\r\n  \x1b[32mvery-long/proof.png\x1b[m)", 32, 8, 1, "/tmp/very-long/proof.png"},
		{"wrapped path", "/tmp/long-name.webp", 8, 3, 1, "/tmp/long-name.webp"},
		{"relative path", "output/proof.jpg", 24, 2, 0, "output/proof.jpg"},
		{"shell home", "~/screens/proof.jpg", 24, 1, 0, "~/screens/proof.jpg"},
		{"ordinary link", "\x1b]8;;https://example.org/a.png\x1b\\/tmp/a.png\x1b]8;;\x1b\\", 24, 2, 0, ""},
		{"printed web URL", "https://example.org/a.png", 32, 16, 0, ""},
		{"unlinked text", "see proof", 24, 6, 0, ""},
		{"outside grid", "/tmp/proof.png", 24, -1, 0, ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			model := newTerminalModel(t)
			model.Resize(tc.cols, 4)
			model.engine.Write([]byte(tc.output))
			term := terminalView{}
			model.SyncScreen(0, tc.cols, 4, &term.frame)
			if got := term.imageAt(f32.Pt(float32(tc.x*8), float32(tc.y*16)), 8, 16); got != tc.want {
				t.Fatalf("image path %q, want %q", got, tc.want)
			}
		})
	}
}
