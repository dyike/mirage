package ui

import (
	"fmt"
	"time"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
)

func (s *sessionView) sampleConnectionStats(now time.Time) bool {
	if s.infoClient == s.client && !s.infoAt.IsZero() && now.Sub(s.infoAt) < time.Second {
		return false
	}
	stats := s.client.ConnectionStats()
	oldRate, oldKnown := s.inputRate, s.inputKnown
	s.sampleInputRate(now, stats)
	changed := stats != s.infoStats || oldRate != s.inputRate || oldKnown != s.inputKnown
	s.infoStats, s.infoAt, s.infoClient = stats, now, s.client
	return changed
}

func (s *sessionView) sampleInputRate(now time.Time, stats session.ConnectionStats) {
	s.inputKnown = stats.VideoFramesKnown && s.infoStats.VideoFramesKnown && s.infoClient == s.client && !s.infoAt.IsZero() && stats.VideoFrames >= s.infoStats.VideoFrames
	if elapsed := now.Sub(s.infoAt).Seconds(); s.inputKnown && elapsed > 0 {
		s.inputRate = float64(stats.VideoFrames-s.infoStats.VideoFrames) / elapsed
	} else {
		s.inputKnown, s.inputRate = false, 0
	}
}

func (s *sessionView) frameRateDescription() string {
	if s.inputKnown {
		return fmt.Sprintf("%.0f in · %.0f out", s.inputRate, s.rate)
	}
	return fmt.Sprintf("%.0f output", s.rate)
}

type connectionDetails struct {
	protocol, transport, encoding string
	pictureLatency, networkRTT    string
	videoActive                   bool
	backend                       string
}

func (s *sessionView) connectionDetails(stats session.ConnectionStats) connectionDetails {
	// Transport RTT and decoder output time do not measure a complete
	// picture/input-to-display path. Without a correlated start and actual
	// presentation timestamp, leave the end-to-end value unmeasured.
	d := connectionDetails{protocol: stats.Protocol, transport: stats.Transport, encoding: "RFB", pictureLatency: "Not measured", networkRTT: formatRTT(stats)}
	if d.protocol == "" {
		d.protocol = "RFB"
		if s.conn.Proto == connection.ProtocolRDP {
			d.protocol = "RDP"
		}
	}
	if d.transport == "" {
		d.transport = "TCP"
		if s.conn.Proto == connection.ProtocolRDP {
			d.transport = "TLS/TCP"
		}
	}
	if stats.Encoding != "" {
		d.encoding = "RFB · " + stats.Encoding
	}
	if s.conn.Proto == connection.ProtocolRDP {
		d.encoding = "RDP · Bitmap graphics"
		if s.client != nil {
			if graphics, _, ok := s.client.RDPStats(); ok {
				d.encoding = rdpStreamDescription(graphics)
			}
		}
		return d
	}
	d.videoActive = (s.screen.video || s.media.State == "Video active") && s.media.Fallback == ""
	d.backend = s.media.Video.Backend
	if d.backend == "" {
		d.backend = "Video decoder"
	}
	if d.videoActive {
		d.transport = "SRTP/UDP · TCP control"
		d.encoding = "Codec pending · " + d.backend
		if s.media.Video.Codec != "" {
			d.encoding = s.media.Video.Codec + " · " + d.backend
		}
	} else if s.media.AudioState == "Receiving AAC-ELD" {
		d.transport = "TCP · SRTP/UDP audio"
	}
	return d
}

func formatRTT(stats session.ConnectionStats) string {
	if stats.RTTSource == "" || stats.RTT < 0 {
		return "Not available"
	}
	if stats.RTT < time.Millisecond {
		return "<1 ms · " + stats.RTTSource
	}
	ms := float64(stats.RTT) / float64(time.Millisecond)
	if ms < 10 {
		return fmt.Sprintf("%.1f ms · %s", ms, stats.RTTSource)
	}
	return fmt.Sprintf("%.0f ms · %s", ms, stats.RTTSource)
}
