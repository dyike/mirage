package ui

import (
	"bytes"
	"image"
	"testing"

	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/media/video"
)

func testFramebuffer(w, h int) *frame.Framebuffer {
	fb := &frame.Framebuffer{W: w, H: h, Pix: make([]byte, w*h*4)}
	for i := range fb.Pix {
		fb.Pix[i] = byte(i * 7)
	}
	return fb
}

// tilePixel returns tile idx's pixel showing framebuffer point p.
func tilePixel(s *screen, idx int, p image.Point) []byte {
	img := s.tiles[idx].img // framebuffer coordinates
	if !p.In(img.Rect) {
		return nil
	}
	return img.Pix[img.PixOffset(p.X, p.Y):][:4]
}

func fbPixel(fb *frame.Framebuffer, p image.Point) []byte {
	i := (p.Y*fb.W + p.X) * 4
	return fb.Pix[i : i+4]
}

func TestTilesAndGutters(t *testing.T) {
	const T = tileSize
	s := newScreen()
	fb := testFramebuffer(2*T+88, T+44)
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.drain()
	if s.cols != 3 || len(s.tiles) != 6 {
		t.Fatalf("cols %d tiles %d", s.cols, len(s.tiles))
	}
	// Tile 1 covers x T..2T plus a one-pixel gutter on each side.
	if t1 := s.tiles[1]; t1.at != image.Pt(T-1, 0) || t1.img.Rect.Size() != image.Pt(T+2, T+1) {
		t.Fatalf("tile 1 at %v size %v", t1.at, t1.img.Rect.Size())
	}
	for _, p := range []image.Point{{T - 1, 0}, {2 * T, T}, {T + 44, 30}} {
		if got := tilePixel(s, 1, p); !bytes.Equal(got, fbPixel(fb, p)) {
			t.Errorf("tile 1 pixel %v = %v, want %v", p, got, fbPixel(fb, p))
		}
	}

	// Tiles are views of the framebuffer: a decoder write shows through
	// without a copy.
	p := image.Pt(T, 10)
	copy(fbPixel(fb, p), []byte{1, 2, 3, 255})
	for _, idx := range []int{0, 1} {
		if got := tilePixel(s, idx, p); !bytes.Equal(got, []byte{1, 2, 3, 255}) {
			t.Errorf("tile %d pixel %v = %v after update", idx, p, got)
		}
	}
	s.mu.Lock()
	gen := s.gen
	s.mu.Unlock()
	s.fbLock.Lock()
	s.pixels(fb, image.Rect(T, 10, T+1, 11))
	s.fbLock.Unlock()
	s.commit(fb, []image.Rectangle{image.Rect(T, 10, T+1, 11)})
	s.drain()
	if s.uiGen != gen || len(s.tiles) != 6 {
		t.Error("an update without a resize recut the tiles")
	}
}

func TestTileSpan(t *testing.T) {
	const T = tileSize
	bounds := image.Rect(0, 0, 2*T+88, T+44)
	for _, test := range []struct {
		r, want image.Rectangle
	}{
		// x=T is tile 1's first column and tile 0's right gutter.
		{image.Rect(T, 10, T+1, 11), image.Rect(0, 0, 2, 1)},
		// x=T-1 is tile 0's last column and tile 1's left gutter.
		{image.Rect(T-1, 10, T, 11), image.Rect(0, 0, 2, 1)},
		{image.Rect(T+5, 10, T+6, 11), image.Rect(1, 0, 2, 1)},
		{image.Rect(T+5, T-1, T+6, T), image.Rect(1, 0, 2, 2)},
		{bounds, image.Rect(0, 0, 3, 2)},
	} {
		if got := tileSpan(test.r, bounds); got != test.want {
			t.Errorf("tileSpan(%v) = %v, want %v", test.r, got, test.want)
		}
	}
}

func TestPixelsIgnoresStaleTiles(t *testing.T) {
	s := newScreen()
	fb := testFramebuffer(300, 200)
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.drain()
	// The decoder grew the framebuffer; drain has not recut the tiles.
	*fb = *testFramebuffer(3*tileSize, 2*tileSize)
	s.fbLock.Lock()
	s.pixels(fb, fb.Bounds()) // must not index past the old tiles
	s.fbLock.Unlock()
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.drain()
	if len(s.tiles) != 6 || s.tilesFB != image.Pt(3*tileSize, 2*tileSize) {
		t.Fatalf("after resize: %d tiles cut from %v", len(s.tiles), s.tilesFB)
	}
	s.fbLock.Lock()
	s.pixels(fb, fb.Bounds())
	s.fbLock.Unlock()
}

// Mac display metadata can resize the framebuffer more than once before an
// update is committed. Returning to the original dimensions can still leave
// new pixel storage: keeping the old tiles then draws the old, cleared image.
func TestTilesFollowReplacedFramebufferAtSameSize(t *testing.T) {
	s := newScreen()
	fb := &frame.Framebuffer{}
	fb.Resize(300, 200)
	s.commit(fb, nil)
	s.drain()

	s.fbLock.Lock()
	fb.Resize(600, 400)
	fb.Resize(300, 200)
	copy(fb.Pix, []byte{20, 80, 140, 255})
	s.pixels(fb, fb.Bounds())
	s.fbLock.Unlock()
	s.commit(fb, nil)
	s.drain()
	if got := tilePixel(s, 0, image.Point{}); !bytes.Equal(got, fb.Pix[:4]) {
		t.Fatalf("tiles kept detached pixels: %v, framebuffer %v", got, fb.Pix[:4])
	}
}

func TestDrainWaitsForDecoder(t *testing.T) {
	s := newScreen()
	fb := testFramebuffer(tileSize+44, tileSize+44)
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
	fb := testFramebuffer(tileSize+44, tileSize+44)
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.drain()
	// The decoder resized the framebuffer; its commit has not run yet.
	*fb = *testFramebuffer(100, 50)
	s.drain()
	if s.uiW != tileSize+44 || len(s.tiles) != 4 {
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
		s.fbLock.Lock()
		s.pixels(fb, dirty[0])
		s.fbLock.Unlock()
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

func TestSnapshotSurvivesRDPFramebufferRelease(t *testing.T) {
	s := newScreen()
	fb := testFramebuffer(30, 20)
	want := bytes.Clone(fb.Pix)
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.fbLock.Lock()
	s.captureFinal(fb)
	s.fbLock.Unlock()
	fb.Resize(0, 0) // RDP clears its borrowed framebuffer before Run returns.

	img := s.snapshot().(*image.RGBA)
	if img.Bounds() != image.Rect(0, 0, 30, 20) || !bytes.Equal(img.Pix, want) {
		t.Fatal("final RDP snapshot changed with released framebuffer")
	}

	// A later channel incarnation must replace, rather than reuse, the old
	// detached picture.
	newer := testFramebuffer(10, 10)
	s.commit(newer, []image.Rectangle{newer.Bounds()})
	if got := s.snapshot().Bounds(); got != newer.Bounds() {
		t.Fatalf("new framebuffer kept old final snapshot bounds %v", got)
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
		s.fbLock.Lock()
		s.pixels(fb, dirty[0])
		s.fbLock.Unlock()
		s.commit(fb, dirty)
		s.drain()
	}
}

func TestVideoReleasesTiles(t *testing.T) {
	s := newScreen()
	fb := testFramebuffer(300, 200)
	s.commit(fb, []image.Rectangle{fb.Bounds()})
	s.drain()
	s.videoFrame(video.Frame{W: 1920, H: 1080})
	s.showVideo()
	if s.tiles != nil {
		t.Fatal("tiles kept while the media stream is drawn")
	}
	// RFB pictures again: the tiles come back with the framebuffer's pixels.
	s.commit(fb, []image.Rectangle{image.Rect(0, 0, 1, 1)})
	s.drain()
	if s.video || len(s.tiles) != 1 || !bytes.Equal(tilePixel(s, 0, image.Pt(299, 199)), fbPixel(fb, image.Pt(299, 199))) {
		t.Fatalf("after RFB update: video %v tiles %d", s.video, len(s.tiles))
	}
}

func TestHiddenScreenCoalescesFramesUntilVisible(t *testing.T) {
	s := newScreen()
	s.setRendering(false)
	var latest *frame.Framebuffer
	for i := 1; i <= 20; i++ {
		latest = testFramebuffer(i*10, 20)
		s.commit(latest, nil)
	}
	s.receiveCursor(image.NewRGBA(image.Rect(0, 0, 2, 2)), image.Pt(1, 1))
	if s.posted || s.cursorPosted || len(s.tiles) != 0 || s.uiW != 0 {
		t.Fatal("hidden screen scheduled rendering")
	}
	// Even a frame callback already queued before switching cannot rebuild tiles.
	s.drain()
	if len(s.tiles) != 0 {
		t.Fatal("stale callback rendered hidden screen")
	}
	s.setRendering(true)
	if s.uiW != 200 || s.uiH != 20 || !s.ready || s.cursorPending {
		t.Fatal("resume did not consume latest state")
	}
	if !bytes.Equal(tilePixel(s, 0, image.Point{}), latest.Pix[:4]) {
		t.Fatal("resume displayed stale pixels")
	}
}
func TestHiddenVideoKeepsOnlyLatestFrame(t *testing.T) {
	s := newScreen()
	s.setRendering(false)
	for i := 1; i <= 20; i++ {
		s.videoFrame(video.Frame{W: i * 10, H: 20})
	}
	if s.vidPosted || s.video || s.pendingVideo.W != 200 {
		t.Fatal("hidden video scheduled rendering or lost newest frame")
	}
	s.showVideo()
	if s.video {
		t.Fatal("queued video callback rendered hidden screen")
	}
	s.setRendering(true)
	if !s.video || s.uiW != 200 {
		t.Fatal("video did not resume from latest frame")
	}
}
