package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/store"
	"image"
	"testing"
)

// Each iteration includes the harness's three layout passes, without GPU work.
func BenchmarkKeyboardLayoutEditor(b *testing.B) {
	a := &App{store: store.OpenAt(b.TempDir())}
	a.openSettings()
	a.settings.keyboard = true
	a.settings.keyboardLayer = "symbols"
	h := &appHarness{root: el.Root(a.settings), size: image.Pt(834, 1194)}
	h.frame()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		h.frame()
	}
}
