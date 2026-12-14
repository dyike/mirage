package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/mirage/pkg/media/frame"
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
	if got := s.connectionDetails(s.infoStats).frameLatency; got != "45 ms" {
		t.Fatal("video redraw changed the sampled display", got)
	}
	if got := s.screen.frameLatencyDescription(); got != "≈200 ±3 ms" {
		t.Fatal("display throttling changed raw measurements", got)
	}
	if !s.sampleConnectionStats(now.Add(time.Second)) {
		t.Fatal("latency-only change did not request a redraw")
	}
	if got := s.connectionDetails(s.infoStats).frameLatency; got != "200 ms" {
		t.Fatal("next sample did not update latency", got)
	}
	s.screen.frameDelayKnown = false
	s.sampleConnectionStats(now.Add(2 * time.Second))
	if got := s.connectionDetails(s.infoStats).frameLatency; got != "Unavailable" {
		t.Fatal("invalid timing retained a numeric latency", got)
	}
}

func TestFrameLatencyDisplayRejectsSingleFrameSpikeAndTracksRealChange(t *testing.T) {
	s := &sessionView{screen: newScreen()}
	now := time.Now()

	// Feed steady 20ms LAN frames.
	for i := range 6 {
		id := i + 1
		s.screen.frames = id
		s.screen.ready = true
		drawAt := now.Add(time.Duration(i) * 16 * time.Millisecond)
		s.screen.recordFrameDraw(id, frame.Timing{
			Source:      drawAt.Add(-20 * time.Millisecond),
			ClockError:  2 * time.Millisecond,
			ClockSynced: true,
		}, drawAt)
	}
	s.sampleConnectionStats(now.Add(100 * time.Millisecond))
	if got := s.connectionDetails(s.infoStats).frameLatency; got != "20 ms" {
		t.Fatalf("steady LAN latency = %q, want 20 ms", got)
	}

	// Inject a single 140ms IDR/VSync spike frame right before the next 1s UI sample.
	spikeAt := now.Add(1200 * time.Millisecond)
	s.screen.frames = 7
	s.screen.recordFrameDraw(7, frame.Timing{
		Source:      spikeAt.Add(-140 * time.Millisecond),
		ClockError:  2 * time.Millisecond,
		ClockSynced: true,
	}, spikeAt)
	s.sampleConnectionStats(spikeAt)
	if got := s.connectionDetails(s.infoStats).frameLatency; got != "20 ms" {
		t.Fatalf("single spike caused display jump to %q, want 20 ms", got)
	}
	// Raw measurement still reflects the actual frame for diagnostics.
	if got := s.screen.frameLatencyDescription(); got != "≈140 ±2 ms" {
		t.Fatalf("raw frameLatencyDescription = %q, want ≈140 ±2 ms", got)
	}

	// Sustained latency increase to 80ms should converge smoothly.
	for i := range 12 {
		id := 8 + i
		s.screen.frames = id
		drawAt := now.Add(2200*time.Millisecond + time.Duration(i)*16*time.Millisecond)
		s.screen.recordFrameDraw(id, frame.Timing{
			Source:      drawAt.Add(-80 * time.Millisecond),
			ClockError:  2 * time.Millisecond,
			ClockSynced: true,
		}, drawAt)
	}
	s.sampleConnectionStats(now.Add(2500 * time.Millisecond))
	if got := s.connectionDetails(s.infoStats).frameLatency; got != "76 ms" && got != "77 ms" && got != "78 ms" && got != "79 ms" && got != "80 ms" {
		t.Fatalf("sustained 80ms latency did not converge: got %q", got)
	}

	// Untimed fallback resets smoothing cleanly.
	fallbackAt := now.Add(3600 * time.Millisecond)
	s.screen.frames = 20
	s.screen.recordFrameDraw(20, frame.Timing{}, fallbackAt)
	s.sampleConnectionStats(fallbackAt)
	if got := s.connectionDetails(s.infoStats).frameLatency; got != "Unavailable" {
		t.Fatalf("untimed fallback left smoothed latency %q, want Unavailable", got)
	}
}
