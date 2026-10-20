package ui

import (
	"fmt"
	"time"
)

func (s *sessionView) sampleRates(now time.Time) bool {
	if now.Sub(s.rateAt) < time.Second {
		return false
	}
	var received int64
	if s.client != nil {
		received = s.client.ReceivedBytes()
	}
	return s.updateRates(now, s.screen.stats(), received)
}

func (s *sessionView) updateRates(now time.Time, frames int, received int64) bool {
	if s.rateAt.IsZero() {
		s.rateAt, s.rateFrames, s.rateBytes = now, frames, received
		return false
	}
	elapsed := now.Sub(s.rateAt).Seconds()
	if elapsed < 1 {
		return false
	}
	fps := float64(max(0, frames-s.rateFrames)) / elapsed
	bitrate := float64(max(0, received-s.rateBytes)) * 8 / elapsed
	changed := fps != s.rate || bitrate != s.bitrate
	s.rate, s.bitrate = fps, bitrate
	s.rateAt, s.rateFrames, s.rateBytes = now, frames, received
	return changed
}

func formatBitrate(bitsPerSecond float64) string {
	if bitsPerSecond >= 1e6 {
		return fmt.Sprintf("%.2f Mbps", bitsPerSecond/1e6)
	}
	return fmt.Sprintf("%.0f kbps", max(0, bitsPerSecond)/1e3)
}
