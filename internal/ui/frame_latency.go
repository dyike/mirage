package ui

import (
	"fmt"
	"time"
)

func (s *screen) frameForDraw(enabled bool) (int, time.Time) {
	if !enabled {
		return 0, time.Time{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ready || s.posted || s.vidPosted {
		return 0, time.Time{}
	}
	return s.frames, s.sourceTime
}

func (s *screen) recordFrameDraw(id int, source, now time.Time) {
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
	s.delayKnown, s.clockMismatch = false, false
	if source.IsZero() {
		return
	}
	delay := now.Sub(source)
	if delay < 0 || delay > 30*time.Second {
		s.clockMismatch = true
		return
	}
	s.frameDelay, s.delayKnown = delay, true
}

// This measures remote frame timestamp to client drawing. It is approximate:
// peer clocks can differ, the server decides which processing stage gets
// timestamped, and OS composition/physical scanout is outside Gio's draw
// callback. It is never a network RTT or an input-to-photon measurement.
func (s *screen) frameLatencyDescription() string {
	if s == nil {
		return "Unavailable"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.delayKnown {
		return fmt.Sprintf("≈%.0f ms", float64(s.frameDelay)/float64(time.Millisecond))
	}
	if s.clockMismatch {
		return "Clock mismatch"
	}
	return "Unavailable"
}
