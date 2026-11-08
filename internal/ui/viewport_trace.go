package ui

import (
	"fmt"
	"image"
	"os"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/mirage/internal/inputtrace"
)

// Only enabled for a diagnostic device launch. Capture the requested transform
// and the subsequent paint separately to distinguish input from layout failures.
func (s *screen) traceViewport(event string) {
	if os.Getenv("MIRAGE_VIDEO_TRACE") != "1" {
		return
	}
	inputtrace.Video(fmt.Sprintf("viewport-%s-%d", event, s.viewMode), struct {
		Mode                                    displayMode
		Framebuffer, View, Canvas, KeyboardView image.Point
		Bounds                                  image.Rectangle
		Scale, Zoom                             float32
		Origin, Pan                             f32.Point
		KeyboardOffset                          float32
		Video                                   bool
		Tiles                                   int
	}{s.viewMode, image.Pt(s.uiW, s.uiH), s.viewSize, s.canvas, s.keyboardView, s.displayBounds(), s.scale, s.zoom, s.origin, s.pan, s.keyboardOffset, s.video, len(s.tiles)})
}
