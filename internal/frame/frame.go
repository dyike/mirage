// Package frame holds the pixel buffer shared by remote desktop protocols
// and renderers.
package frame

import (
	"image"
	"time"
)

// Framebuffer is the remote screen as tightly packed RGBA (stride W*4).
// Protocol readers write it and set the alpha channel to 0xFF. Readers and
// renderers must use the same external lock when accessing it concurrently.
type Framebuffer struct {
	W, H int
	Pix  []byte
	// SourceTime is the remote frame's protocol timestamp, if supplied.
	// It is a wall-clock time, so cross-host latency remains an estimate.
	SourceTime time.Time
}

// Resize sets the dimensions and clears the pixels, reusing storage when
// possible. The caller must hold the framebuffer's external lock.
func (f *Framebuffer) Resize(w, h int) {
	f.W, f.H = w, h
	f.SourceTime = time.Time{}
	if n := w * h * 4; cap(f.Pix) >= n {
		f.Pix = f.Pix[:n]
		clear(f.Pix)
	} else {
		f.Pix = make([]byte, n)
	}
}

// Bounds returns the framebuffer rectangle.
func (f *Framebuffer) Bounds() image.Rectangle { return image.Rect(0, 0, f.W, f.H) }
