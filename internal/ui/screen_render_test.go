package ui

import (
	"image"
	"image/color"
	"testing"

	"github.com/dyike/keel/gio/gpu/headless"
	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/media/video"
)

// Exercise the GPU's cached textures, not just the CPU tile data. In
// particular the first painted update must replace empty startup storage.
func TestOrdinaryPictureRendering(t *testing.T) {
	s := newScreen()
	fb := &frame.Framebuffer{}
	fb.Resize(5120, 2880)
	h := &appHarness{root: s}
	w, err := headless.NewWindow(1194, 834)
	if err != nil {
		t.Skipf("offscreen rendering unavailable: %v", err)
	}
	defer w.Release()
	s.commit(fb, nil)
	s.drain() // metadata prepared empty tiles before the first actual picture
	s.fbLock.Lock()
	fb.Resize(5121, 2880)
	fb.Resize(5120, 2880)
	s.fbLock.Unlock()
	paint := func(stage string, c color.RGBA) {
		t.Helper()
		s.fbLock.Lock()
		for i := 0; i < len(fb.Pix); i += 4 {
			copy(fb.Pix[i:i+4], []byte{c.R, c.G, c.B, c.A})
		}
		s.pixels(fb, fb.Bounds())
		s.fbLock.Unlock()
		s.commit(fb, nil)
		s.drain()
		h.frame()
		if err := w.Frame(&h.ops); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 1194, 834))
		if err := w.Screenshot(img); err != nil {
			t.Fatal(err)
		}
		for _, p := range []image.Point{{131, 271}, {600, 417}, {1081, 611}} {
			if got := img.RGBAAt(p.X, p.Y); got != c {
				t.Errorf("%s: pixel %v = %v, want %v", stage, p, got, c)
			}
		}
	}
	paint("startup", color.RGBA{255, 0, 0, 255})
	paint("texture update", color.RGBA{0, 255, 0, 255})
	s.videoFrame(video.Frame{W: 5120, H: 2880})
	s.showVideo()
	paint("video fallback", color.RGBA{0, 0, 255, 255})
	s.showVideo() // a queued surface notification after ordinary pixels
	paint("late video notification", color.RGBA{255, 255, 0, 255})
}
