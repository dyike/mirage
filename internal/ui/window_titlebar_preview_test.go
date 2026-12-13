//go:build (windows || linux) && !android

package ui

import (
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/core"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopSessionHeaderDensity(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	s.hideBar, s.sidebarCollapsed = true, true
	h.root = s.a.WindowContent()
	w := new(desktopTestWindow)
	restore := core.SetCurrentWindow(w)
	defer restore()
	for _, width := range []int{1194, 600} {
		h.size = image.Pt(width, 180)
		h.frame()
		h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(width/2), 2)})
		h.frame()
		if s.a.unifiedNavigation() {
			tabs := h.control(t, "Session tabs", semantic.Unknown)
			if tabs.Max.Y > 39 || hasSessionControl(h, "Mirage brand") {
				t.Fatalf("redundant or oversized header: %v", tabs)
			}
		} else {
			brand := h.control(t, "Mirage brand", semantic.Unknown)
			if brand.Dy() > 20 || brand.Dx() > 70 {
				t.Fatalf("brand overwhelms compact titlebar: %v", brand)
			}
		}
		if directory := os.Getenv("MIRAGE_DESKTOP_PREVIEW"); directory != "" {
			name := "desktop-header.png"
			if width == 600 {
				name = "desktop-header-narrow.png"
			}
			file, err := os.Create(filepath.Join(directory, name))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, snapshotHarness(t, h))
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}
