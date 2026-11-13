package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/mirage/internal/frame"
)

func TestFrameLatencyFollowsDrawnPictureAndCountsCoalescedOutputOnce(t *testing.T) {
	s := touchScreen()
	fb := testFramebuffer(300, 200)
	source := time.Now().Add(-100 * time.Millisecond)
	for i := range 3 {
		fb.Timing = frame.Timing{Source: source.Add(time.Duration(i) * time.Millisecond)}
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
	if id != 3 || at.Source != source.Add(2*time.Millisecond) {
		t.Fatal("coalescing retained a superseded picture's time", id, at)
	}
	s.recordFrameDraw(id, at, time.Now())
	if s.stats() != 1 || s.frameLatencyDescription() != "Clock unverified" {
		t.Fatal("uncalibrated source clock became a numeric delay", s.stats(), s.frameLatencyDescription())
	}
	layoutPresentation(s, true, image.Pt(800, 600))
	if s.stats() != 1 || s.frameLatencyDescription() != "Clock unverified" {
		t.Fatal("redrawing an unchanged picture inflated FPS or frame latency")
	}
	// A fallback with no source timestamp cannot inherit the last video delay.
	fb.Timing = frame.Timing{}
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
		s.recordFrameDraw(1, frame.Timing{Source: time.Now().Add(offset)}, time.Now())
		if s.frameLatencyDescription() != "Clock unverified" {
			t.Fatal("unverified clock offset became a numeric latency", offset, s.frameLatencyDescription())
		}
	}
}

func TestFrameLatencyUsesOnlyCalibratedFrameAndReportsError(t *testing.T) {
	s := touchScreen()
	s.frames, s.ready = 1, true
	now := time.Now()
	s.recordFrameDraw(1, frame.Timing{Source: now.Add(-45 * time.Millisecond), ClockError: 3 * time.Millisecond, ClockSynced: true}, now)
	if got := s.frameLatencyDescription(); got != "≈45 ±3 ms" {
		t.Fatal("calibrated picture delay was lost", got)
	}
	s.frames = 2
	s.recordFrameDraw(2, frame.Timing{Source: now.Add(-time.Millisecond), ClockError: 3 * time.Millisecond, ClockSynced: true}, now)
	if got := s.frameLatencyDescription(); got != "<4 ms" {
		t.Fatal("uncertainty was shown as fake precision", got)
	}
}

func TestFrameLatencyDisplaySamplesOncePerSecond(t *testing.T) {
	s := &sessionView{screen: newScreen()}
	now := time.Now()
	s.screen.frameDelayKnown = true
	s.screen.frameDelay = 45 * time.Millisecond
	s.screen.frameClockError = 3 * time.Millisecond
	if !s.sampleConnectionStats(now) {
		t.Fatal("initial latency did not request a redraw")
	}
	s.screen.frameDelay = 200 * time.Millisecond
	if s.sampleConnectionStats(now.Add(100 * time.Millisecond)) {
		t.Fatal("latency refreshed faster than once a second")
	}
	if got := s.connectionDetails(s.infoStats).frameLatency; got != "≈45 ±3 ms" {
		t.Fatal("video redraw changed the sampled display", got)
	}
	if got := s.screen.frameLatencyDescription(); got != "≈200 ±3 ms" {
		t.Fatal("display throttling changed raw measurements", got)
	}
	if !s.sampleConnectionStats(now.Add(time.Second)) {
		t.Fatal("latency-only change did not request a redraw")
	}
	if got := s.connectionDetails(s.infoStats).frameLatency; got != "≈200 ±3 ms · ↑ +155 ms" {
		t.Fatal("next sample did not update latency", got)
	}
	s.screen.frameDelayKnown = false
	s.sampleConnectionStats(now.Add(2 * time.Second))
	if got := s.connectionDetails(s.infoStats).frameLatency; got != "Unavailable" {
		t.Fatal("invalid timing retained a numeric latency", got)
	}
}

func TestLatencyChangesRespectClockUncertaintyAndSource(t *testing.T) {
	previous := latencyReading{source: "frame", value: 100 * time.Millisecond, uncertainty: 3 * time.Millisecond}
	for _, tc := range []struct {
		reading latencyReading
		want    string
	}{
		{latencyReading{source: "frame", value: 124 * time.Millisecond, uncertainty: 3 * time.Millisecond}, " · ↑ +24 ms"},
		{latencyReading{source: "frame", value: 82 * time.Millisecond, uncertainty: 3 * time.Millisecond}, " · ↓ −18 ms"},
		{latencyReading{source: "frame", value: 105 * time.Millisecond, uncertainty: 3 * time.Millisecond}, " · →"},
		{latencyReading{source: "rtt:TCP", value: 20 * time.Millisecond}, ""},
		{latencyReading{text: "Unavailable"}, ""},
	} {
		if got := tc.reading.changeFrom(previous); got != tc.want {
			t.Fatalf("change=%q want=%q", got, tc.want)
		}
	}
}
