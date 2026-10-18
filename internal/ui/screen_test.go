package ui

import (
	"bytes"
	"image"
	"testing"

	"github.com/dyike/mirage/internal/rfb"
)

func testFramebuffer(w, h int) *rfb.Framebuffer {
	fb := &rfb.Framebuffer{W: w, H: h, Pix: make([]byte, w*h*4)}
	for i := range fb.Pix {
		fb.Pix[i] = byte(i * 7)
	}
	return fb
}

// tilePixel returns tile idx's pixel showing framebuffer point p.
func tilePixel(s *screen, idx int, p image.Point) []byte {
	t := s.tiles[idx]
	return t.img.Pix[t.img.PixOffset(p.X-t.at.X, p.Y-t.at.Y):][:4]
}

func fbPixel(fb *rfb.Framebuffer, p image.Point) []byte {
	i := (p.Y*fb.W + p.X) * 4
	return fb.Pix[i : i+4]
}

func TestTilesAndGutters(t *testing.T) {
	s := newScreen()
	fb := testFramebuffer(600, 300)
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.drain()
	if s.cols != 3 || len(s.tiles) != 6 {
		t.Fatalf("cols %d tiles %d", s.cols, len(s.tiles))
	}
	// Tile 1 covers x 256..512 plus a one-pixel gutter on each side.
	if t1 := s.tiles[1]; t1.at != image.Pt(255, 0) || t1.img.Rect.Size() != image.Pt(258, 257) {
		t.Fatalf("tile 1 at %v size %v", t1.at, t1.img.Rect.Size())
	}
	for _, p := range []image.Point{{255, 0}, {512, 256}, {300, 30}} {
		if got := tilePixel(s, 1, p); !bytes.Equal(got, fbPixel(fb, p)) {
			t.Errorf("tile 1 pixel %v = %v, want %v", p, got, fbPixel(fb, p))
		}
	}
	first := s.tiles[1].img

	// A change at x=256, the first column of tile 1, is also tile 0's
	// right gutter; tile 2 is untouched.
	p := image.Pt(256, 10)
	copy(fbPixel(fb, p), []byte{1, 2, 3, 255})
	s.commit(fb, []image.Rectangle{image.Rect(256, 10, 257, 11)})
	s.mu.Lock()
	d0, d1, d2 := s.dirty[0], s.dirty[1], s.dirty[2]
	s.mu.Unlock()
	if d0.Empty() || d1.Empty() || !d2.Empty() {
		t.Fatalf("dirty tiles 0,1,2 = %v %v %v", d0, d1, d2)
	}
	if !d1.In(image.Rect(255, 9, 258, 12)) {
		t.Errorf("tile 1 dirty area %v is larger than the change plus gutter", d1)
	}
	s.drain()
	for _, idx := range []int{0, 1} {
		if got := tilePixel(s, idx, p); !bytes.Equal(got, []byte{1, 2, 3, 255}) {
			t.Errorf("tile %d pixel %v = %v after update", idx, p, got)
		}
	}
	if s.tiles[1].img != first {
		t.Error("update replaced the tile image instead of updating it")
	}
}

func TestDrainWaitsForDecoder(t *testing.T) {
	s := newScreen()
	fb := testFramebuffer(300, 300)
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.fbLock.Lock() // the decoder is mid-rectangle
	s.drain()
	if s.tiles != nil {
		t.Fatal("drain copied pixels while the decoder held the framebuffer")
	}
	s.fbLock.Unlock()
	s.drain()
	if len(s.tiles) != 4 {
		t.Fatalf("drain after the decoder finished: %d tiles", len(s.tiles))
	}
}

func TestDrainSkipsUncommittedResize(t *testing.T) {
	s := newScreen()
	fb := testFramebuffer(300, 300)
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.drain()
	// The decoder resized the framebuffer; its commit has not run yet.
	*fb = *testFramebuffer(100, 50)
	s.drain()
	if s.uiW != 300 || len(s.tiles) != 4 {
		t.Fatalf("drain used a framebuffer of the wrong size: %dx tiles %d", s.uiW, len(s.tiles))
	}
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.drain()
	if s.uiW != 100 || len(s.tiles) != 1 {
		t.Fatalf("after commit: width %d tiles %d", s.uiW, len(s.tiles))
	}
}

func TestSteadyStateAllocations(t *testing.T) {
	s := newScreen()
	fb := testFramebuffer(1024, 768)
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.drain()
	dirty := []image.Rectangle{fb.Bounds()}
	allocs := testing.AllocsPerRun(50, func() {
		s.commit(fb, dirty)
		s.drain()
	})
	if allocs > 4 { // the posted drain closure; no pixel buffers
		t.Errorf("%.0f allocations per full-screen update", allocs)
	}
}

func TestSnapshotOwnsPixels(t *testing.T) {
	s := newScreen()
	if s.snapshot() != nil {
		t.Fatal("empty screen has a snapshot")
	}
	fb := testFramebuffer(30, 20)
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	img := s.snapshot().(*image.RGBA)
	if img.Bounds() != fb.Bounds() || !bytes.Equal(img.Pix, fb.Pix) {
		t.Fatal("snapshot differs from framebuffer")
	}
	before := img.Pix[0]
	fb.Pix[0]++
	if img.Pix[0] != before {
		t.Fatal("snapshot aliases the decoder's pixels")
	}
}

func BenchmarkFullScreenUpdate(b *testing.B) {
	s := newScreen()
	fb := testFramebuffer(2880, 1800)
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.drain()
	dirty := []image.Rectangle{fb.Bounds()}
	b.SetBytes(int64(len(fb.Pix)))
	b.ReportAllocs()
	for b.Loop() {
		s.commit(fb, dirty)
		s.drain()
	}
}
