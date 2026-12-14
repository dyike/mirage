package ui

import (
	"image"
	"testing"
	"time"

	gioapp "github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/mirage/pkg/media/video"
)

type testPresentation struct {
	submitted, presented uint64
	closed               bool
	onRead               func()
}

func (p *testPresentation) PresentationSeq() (uint64, bool) {
	n := p.submitted
	if p.onRead != nil {
		p.onRead()
	}
	return n, true
}
func (p *testPresentation) FramesPresented(n uint64) {
	if !p.closed && n <= p.submitted && n > p.presented {
		p.presented = n
	}
}

func layoutPresentation(s *screen, enabled bool, size image.Point) {
	var ops op.Ops
	var router input.Router
	gtx := gioapp.NewContext(&ops, gioapp.FrameEvent{Now: time.Now(), Size: size, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: router.Source()})
	if !enabled {
		gtx = gtx.Disabled()
	}
	s.Layout(gtx)
	// Only build ops and route input. No GPU renderer samples the synthetic
	// surface handles used by the mode-transition unit tests below.
	router.Frame(&ops)
}

func TestPresentationCoalescesAndIgnoresMeasurement(t *testing.T) {
	s := touchScreen()
	p := &testPresentation{}
	s.presentation = p
	fb := testFramebuffer(300, 200)
	for range 3 {
		s.commit(fb, nil)
		p.submitted++
	}
	layoutPresentation(s, true, image.Pt(800, 600))
	if p.presented != 0 {
		t.Fatal("acknowledged callbacks whose drain is still queued")
	}
	s.drain()
	layoutPresentation(s, false, image.Pt(800, 600))
	if p.presented != 0 {
		t.Fatal("measurement pass counted as presentation")
	}
	layoutPresentation(s, true, image.Pt(800, 600))
	if p.presented != 3 {
		t.Fatalf("coalesced draw retired %d of 3 frames", p.presented)
	}
}

func TestPresentationWaitsForSuccessfulDrain(t *testing.T) {
	s := touchScreen()
	p := &testPresentation{submitted: 1}
	s.presentation = p
	fb := testFramebuffer(300, 200)
	s.commit(fb, nil)
	s.drain()
	s.commit(fb, nil)
	p.submitted = 2
	s.fbLock.Lock()
	s.drain()
	s.fbLock.Unlock()
	layoutPresentation(s, true, image.Pt(800, 600))
	if p.presented != 0 {
		t.Fatal("TryLock failure counted as ready")
	}
	s.drain()
	layoutPresentation(s, true, image.Pt(800, 600))
	if p.presented != 2 {
		t.Fatal("successful retry did not retire coalesced frames")
	}
	// An uncommitted resize invalidates the prepared tiles.
	*fb = *testFramebuffer(200, 100)
	s.drain()
	p.submitted = 3
	layoutPresentation(s, true, image.Pt(800, 600))
	if p.presented != 2 {
		t.Fatal("stale framebuffer counted as presented")
	}
	s.commit(fb, nil)
	s.drain()
	layoutPresentation(s, true, image.Pt(800, 600))
	if p.presented != 3 {
		t.Fatal("resize never became ready")
	}
}

func TestPresentationCapturesSequenceBeforeReadiness(t *testing.T) {
	s := touchScreen()
	p := &testPresentation{submitted: 1}
	s.presentation = p
	fb := testFramebuffer(300, 200)
	s.commit(fb, nil)
	s.drain()
	p.onRead = func() { p.onRead = nil; s.commit(fb, nil); p.submitted++ }
	layoutPresentation(s, true, image.Pt(800, 600))
	if p.presented != 0 {
		t.Fatal("queued update raced past readiness check")
	}
	s.drain()
	layoutPresentation(s, true, image.Pt(800, 600))
	if p.presented != 2 {
		t.Fatal("new submission did not retire on the next draw")
	}
}

func TestPresentationAcrossVideoAndCPUModeCoalescing(t *testing.T) {
	s := touchScreen()
	p := &testPresentation{submitted: 1}
	s.presentation = p
	fb := testFramebuffer(300, 200)
	s.commit(fb, nil)
	s.drain()
	videoFrame := func() { s.videoFrame(video.Frame{W: 1280, H: 720, Surface: 1}); p.submitted++ }
	videoFrame() // queues showVideo
	s.commit(fb, nil)
	p.submitted++ // queues drain
	videoFrame()  // coalesces into the earlier showVideo
	s.showVideo()
	s.drain()
	if !s.video {
		t.Fatal("stale CPU drain replaced the newer coalesced video")
	}
	layoutPresentation(s, true, image.Pt(800, 600))
	if p.presented != 4 {
		t.Fatalf("video watermark=%d", p.presented)
	}
	videoFrame()
	s.commit(fb, nil)
	p.submitted++
	s.drain()
	s.showVideo() // stale video preparation must not undo CPU mode
	if s.video {
		t.Fatal("stale showVideo replaced a newer CPU commit")
	}
	layoutPresentation(s, true, image.Pt(800, 600))
	if p.presented != 6 {
		t.Fatalf("CPU watermark=%d", p.presented)
	}
}

func TestPresentationRequiresDrawableContentAndConnectionIdentity(t *testing.T) {
	s := touchScreen()
	p := &testPresentation{submitted: 1}
	s.presentation = p
	s.ready = true
	layoutPresentation(s, true, image.Pt(800, 600))
	if p.presented != 0 {
		t.Fatal("empty black background counted as remote content")
	}
	fb := testFramebuffer(300, 200)
	s.commit(fb, nil)
	s.drain()
	layoutPresentation(s, true, image.Point{})
	if p.presented != 0 {
		t.Fatal("zero-size view counted as presentation")
	}
	p.closed = true
	newScreen := touchScreen()
	newConnection := &testPresentation{submitted: 8}
	newScreen.presentation = newConnection
	layoutPresentation(s, true, image.Pt(800, 600))
	if newConnection.presented != 0 || p.presented != 0 {
		t.Fatal("old screen reported to the new connection")
	}
}

func TestPresentationCropsCodedVideoPadding(t *testing.T) {
	s := touchScreen()
	p := &testPresentation{submitted: 1}
	s.presentation = p
	s.videoFrame(video.Frame{W: 1920, H: 1080, Surface: 1, SurfaceSize: image.Pt(1920, 1088)})
	s.showVideo()
	layoutPresentation(s, true, image.Pt(1920, 1080))
	if s.uiW != 1920 || s.uiH != 1080 || p.presented != 1 {
		t.Fatal("coded padding changed desktop geometry or readiness")
	}
	// The texture keeps its actual backing dimensions; the drawing clip is
	// the logical size, so eight padded rows cannot stretch into the screen.
	if s.surfOp.Size() != image.Pt(1920, 1088) {
		t.Fatal("native texture was resized instead of clipped", s.surfOp.Size())
	}
}

func TestVideoSurfaceChangesOnlyWhenDrawn(t *testing.T) {
	s := touchScreen()
	s.videoFrame(video.Frame{W: 320, H: 240, Surface: 1})
	s.showVideo()
	layoutPresentation(s, true, image.Pt(320, 240))
	ref, size, generation := s.surf.Current()
	if ref != 1 || size != image.Pt(320, 240) {
		t.Fatal("first video picture not published")
	}
	// These frames arrive while the renderer can still be reading the
	// previous ops. None may replace or release its sampled picture.
	for i := uintptr(2); i <= 20; i++ {
		s.videoFrame(video.Frame{W: 320, H: 240, Surface: i})
	}
	if got, _, gen := s.surf.Current(); got != ref || gen != generation {
		t.Fatalf("decoder replaced an in-flight picture: surface=%d generation=%d", got, gen)
	}
	s.showVideo()
	layoutPresentation(s, false, image.Pt(320, 240))
	if got, _, gen := s.surf.Current(); got != ref || gen != generation {
		t.Fatal("measurement advanced video buffer lifetime")
	}
	layoutPresentation(s, true, image.Pt(320, 240))
	if got, _, gen := s.surf.Current(); got != 20 || gen != generation+1 {
		t.Fatalf("draw did not coalesce to the latest video picture: surface=%d generation=%d", got, gen)
	}
}
