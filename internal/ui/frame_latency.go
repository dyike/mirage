package ui

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/dyike/mirage/pkg/media/frame"
)

func (s *screen) frameForDraw(enabled bool) (int, frame.Timing) {
	if !enabled {
		return 0, frame.Timing{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ready || s.posted || s.vidPosted {
		return 0, frame.Timing{}
	}
	return s.frames, s.sourceTime
}

func (s *screen) recordFrameDraw(id int, timing frame.Timing, now time.Time) {
	if id == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id <= s.drawnFrame || id != s.frames || !s.ready || s.posted || s.vidPosted {
		return
	}
	s.drawnFrame = id
	s.drawnFrames++
	s.frameDelayKnown = false
	s.frameClockUnverified = !timing.Source.IsZero()
	if timing.Source.IsZero() || !timing.ClockSynced || timing.ClockError < 0 {
		s.frameDelayCount, s.frameDelayNext, s.frameDelaySmoothKnown = 0, 0, false
		return
	}
	delay := now.Sub(timing.Source)
	if delay < -timing.ClockError || delay > 30*time.Second {
		s.frameDelayCount, s.frameDelayNext, s.frameDelaySmoothKnown = 0, 0, false
		return
	}
	s.frameDelay, s.frameClockError, s.frameDelayKnown = delay, timing.ClockError, true
	s.frameClockUnverified = false

	// Reject isolated single-frame spikes (VSync miss, IDR burst, wake-from-still)
	// with a small rolling median followed by a light EMA for the info readout.
	clamped := max(0, delay)
	s.frameDelaySamples[s.frameDelayNext] = clamped
	s.frameDelayNext = (s.frameDelayNext + 1) % len(s.frameDelaySamples)
	if s.frameDelayCount < len(s.frameDelaySamples) {
		s.frameDelayCount++
	}
	var sorted [len(s.frameDelaySamples)]time.Duration
	copy(sorted[:s.frameDelayCount], s.frameDelaySamples[:s.frameDelayCount])
	slices.Sort(sorted[:s.frameDelayCount])
	median := sorted[s.frameDelayCount/2]
	if !s.frameDelaySmoothKnown {
		s.frameDelaySmooth = median
		s.frameDelaySmoothKnown = true
	} else {
		s.frameDelaySmooth = (s.frameDelaySmooth*7 + median*3) / 10
	}
}

// Numeric values require a matched two-way clock exchange. Clock error is
// included in the display; RTT itself is never presented as picture latency.
// The endpoint is client drawing, not physical panel scanout.
func (s *screen) frameLatencyDescription() string {
	if s == nil {
		return "Unavailable"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.frameDelayKnown {
		if s.frameDelay < s.frameClockError {
			return fmt.Sprintf("<%.0f ms", math.Ceil(float64(s.frameDelay+s.frameClockError)/float64(time.Millisecond)))
		}
		return fmt.Sprintf("≈%.0f ±%.0f ms", float64(s.frameDelay)/float64(time.Millisecond), math.Ceil(float64(s.frameClockError)/float64(time.Millisecond)))
	}
	if s.frameClockUnverified {
		return "Clock unverified"
	}
	return "Unavailable"
}
