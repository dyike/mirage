package ui

import (
	"image"
	"testing"
	"time"
)

func TestFrameLatencyFollowsDrawnPictureAndCountsCoalescedOutputOnce(t *testing.T) {
	s := touchScreen()
	fb := testFramebuffer(300, 200)
	source := time.Now().Add(-100 * time.Millisecond)
	for i := range 3 {
		fb.SourceTime = source.Add(time.Duration(i) * time.Millisecond)
		s.commit(fb, nil)
	}
	if id, _ := s.frameForDraw(true); id != 0 {
		t.Fatal("undrained picture was eligible for timing")
	}
	s.drain()
	layoutPresentation(s, false, image.Pt(800, 600))
	if s.stats() != 0 || s.frameLatencyDescription() != "Unavailable" {
		t.Fatal("measurement-only layout counted as output or latency")
	}
	id, at := s.frameForDraw(true)
	if id != 3 || at != source.Add(2*time.Millisecond) {
		t.Fatal("coalescing retained a superseded picture's time", id, at)
	}
	s.recordFrameDraw(id, at, at.Add(75*time.Millisecond))
	if s.stats() != 1 || s.frameLatencyDescription() != "≈75 ms" {
		t.Fatal("did not measure source to client draw", s.stats(), s.frameLatencyDescription())
	}
	layoutPresentation(s, true, image.Pt(800, 600))
	if s.stats() != 1 || s.frameLatencyDescription() != "≈75 ms" {
		t.Fatal("redrawing an unchanged picture inflated FPS or frame latency")
	}
	// A fallback with no source timestamp cannot inherit the last video delay.
	fb.SourceTime = time.Time{}
	s.commit(fb, nil)
	s.drain()
	layoutPresentation(s, true, image.Pt(800, 600))
	if s.stats() != 2 || s.frameLatencyDescription() != "Unavailable" {
		t.Fatal("untimed fallback retained an earlier frame's measurement")
	}
}

func TestFrameLatencyRejectsClockMismatchWithoutClamping(t *testing.T) {
	for _, source := range []time.Time{time.Now().Add(time.Second), time.Now().Add(-time.Minute)} {
		s := touchScreen()
		s.frames, s.ready = 1, true
		s.recordFrameDraw(1, source, time.Now())
		if s.frameLatencyDescription() != "Clock mismatch" {
			t.Fatal("clock mismatch became a numeric latency", s.frameLatencyDescription())
		}
	}
}
