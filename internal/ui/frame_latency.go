package ui

import (
	"fmt"
	"math"
	"time"

	"github.com/dyike/mirage/internal/frame"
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
		return
	}
	delay := now.Sub(timing.Source)
	if delay < -timing.ClockError || delay > 30*time.Second {
		return
	}
	s.frameDelay, s.frameClockError, s.frameDelayKnown = delay, timing.ClockError, true
	s.frameClockUnverified = false
}

// Numeric values require a matched two-way clock exchange. Clock error is
// included in the display; RTT itself is never presented as picture latency.
// The endpoint is client drawing, not physical panel scanout.
type latencyReading struct {
	text, source       string
	value, uncertainty time.Duration
}

func (s *screen) frameLatencyDescription() string { return s.frameLatencyReading().text }
func (s *screen) frameLatencyReading() latencyReading {
	if s == nil {
		return latencyReading{text: "Unavailable"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.frameDelayKnown {
		r := latencyReading{source: "frame", value: s.frameDelay, uncertainty: s.frameClockError}
		if s.frameDelay < s.frameClockError {
			r.text = fmt.Sprintf("<%.0f ms", math.Ceil(float64(s.frameDelay+s.frameClockError)/float64(time.Millisecond)))
		} else {
			r.text = fmt.Sprintf("≈%.0f ±%.0f ms", float64(s.frameDelay)/float64(time.Millisecond), math.Ceil(float64(s.frameClockError)/float64(time.Millisecond)))
		}
		return r
	}
	if s.frameClockUnverified {
		return latencyReading{text: "Clock unverified"}
	}
	return latencyReading{text: "Unavailable"}
}

func (r latencyReading) changeFrom(previous latencyReading) string {
	if r.source == "" || r.source != previous.source {
		return ""
	}
	delta := r.value - previous.value
	// Do not turn clock uncertainty or sub-millisecond rounding into a trend.
	tolerance := max(time.Millisecond, r.uncertainty+previous.uncertainty)
	if delta <= tolerance && delta >= -tolerance {
		return " · →"
	}
	if delta > 0 {
		return fmt.Sprintf(" · ↑ +%.0f ms", float64(delta)/float64(time.Millisecond))
	}
	return fmt.Sprintf(" · ↓ −%.0f ms", float64(-delta)/float64(time.Millisecond))
}
