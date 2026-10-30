package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/locale"
	"github.com/dyike/keel/ui/theme"
)

type desktopTestWindow struct {
	minimized, closed, maximized bool
	dragWidth                    float32
	dragX                        float32
}

func (*desktopTestWindow) Frameless() bool                       { return true }
func (*desktopTestWindow) Focused() bool                         { return true }
func (w *desktopTestWindow) TitleBarArea(x, _, width, _ float32) { w.dragX, w.dragWidth = x, width }
func (w *desktopTestWindow) Minimize()                           { w.minimized = true }
func (w *desktopTestWindow) ToggleMaximize()                     { w.maximized = !w.maximized }
func (w *desktopTestWindow) Maximized() bool                     { return w.maximized }
func (w *desktopTestWindow) Close()                              { w.closed = true }

func TestWindowsTitleControlsStayOutsideSessionAndDialogs(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	h.root = s.a.WindowContent()
	w := &desktopTestWindow{}
	restore := core.SetCurrentWindow(w)
	defer restore()
	labels := locale.Current()
	h.frame()
	shot := snapshotHarness(t, h)
	if got := color.NRGBAModel.Convert(shot.At(2, 2)); got != theme.Subtle {
		t.Fatalf("session background painted over title bar: got %v want %v", got, theme.Subtle)
	}
	if dir := os.Getenv("MIRAGE_DESKTOP_PREVIEW"); dir != "" {
		file, err := os.Create(filepath.Join(dir, "desktop-window-controls.png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(file, shot)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, size := range []image.Point{{1194, 834}, {480, 360}} {
		h.size = size
		h.frame()
		canvas := h.control(t, "Remote desktop canvas", semantic.Unknown)
		for _, label := range []string{labels.Minimize, labels.Maximize, labels.Close} {
			button := h.control(t, label, semantic.Button)
			if !button.In(image.Rectangle{Max: size}) || button.Overlaps(canvas) || button.Max.Y > 39 {
				t.Fatalf("window button overlaps content: %s %v", label, button)
			}
		}
	}
	if w.dragWidth <= 0 || s.a.viewPx.Y != h.size.Y-39 {
		t.Fatalf("title bar did not reserve its own area: drag=%v viewport=%v", w.dragWidth, s.a.viewPx)
	}
	for _, name := range []string{"Hide connections", "Collapse menu"} {
		bounds := h.control(t, name, semantic.Button)
		if bounds.Max.Y > 38 || float32(bounds.Max.X) > w.dragX {
			t.Fatalf("navigation toggle is outside title bar or inside drag region: %s %v drag=%v", name, bounds, w.dragX)
		}
	}
	canvas := s.screen.viewSize
	tapToolbarControl(t, h, "Hide connections")
	tapToolbarControl(t, h, "Collapse menu")
	if !s.hideBar || hasSessionControl(h, "Session connections sidebar") || canvas != s.screen.viewSize {
		t.Fatal("title toggles did not collapse navigation or resized the canvas")
	}
	tapToolbarControl(t, h, "Show connections")
	tapToolbarControl(t, h, "Expand menu")
	tapToolbarControl(t, h, labels.Minimize)
	tapToolbarControl(t, h, labels.Maximize)
	if !w.minimized || !w.maximized {
		t.Fatal("window controls did not invoke the native actions")
	}
	tapToolbarControl(t, h, labels.Restore)
	if w.maximized {
		t.Fatal("restore did not leave maximized mode")
	}
	s.a.openSettings()
	h.frame()
	tapToolbarControl(t, h, labels.Close)
	if !w.closed || len(s.screen.input.(*recordedInput).q) != 0 {
		t.Fatal("dialog blocked title controls or sent remote input")
	}
}
