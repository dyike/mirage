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
	s.recordFrameDraw(id, at)
	if s.stats() != 1 || s.frameLatencyDescription() != "Clock unverified" {
		t.Fatal("uncalibrated source clock became a numeric delay", s.stats(), s.frameLatencyDescription())
	}
	layoutPresentation(s, true, image.Pt(800, 600))
	if s.stats() != 1 || s.frameLatencyDescription() != "Clock unverified" {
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

func TestFrameLatencyNeverTreatsCrossHostClockDifferenceAsDelay(t *testing.T) {
	// Small, plausible offsets are no more trustworthy than obviously large
	// ones: 2.5 seconds could be entirely peer clock skew, not picture delay.
	for _, offset := range []time.Duration{0, -75 * time.Millisecond, -1300 * time.Millisecond, -2500 * time.Millisecond, time.Second, -time.Minute} {
		s := touchScreen()
		s.frames, s.ready = 1, true
		s.recordFrameDraw(1, time.Now().Add(offset))
		if s.frameLatencyDescription() != "Clock unverified" {
			t.Fatal("unverified clock offset became a numeric latency", offset, s.frameLatencyDescription())
		}
	}
}
