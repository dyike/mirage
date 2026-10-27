package ui

import "time"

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

func (s *screen) recordFrameDraw(id int, source time.Time) {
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
	s.frameClockUnverified = !source.IsZero()
}

// RTP/RTCP and RDP timestamps identify the peer's frame time, but do not
// establish its clock offset from this device. Even a stable, plausible
// difference can contain seconds of clock error. Until that offset and the
// measurement endpoints are verified, do not publish a numeric frame delay.
func (s *screen) frameLatencyDescription() string {
	if s == nil {
		return "Unavailable"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.frameClockUnverified {
		return "Clock unverified"
	}
	return "Unavailable"
}
