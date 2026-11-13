package ui

import (
	"fmt"
	"time"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
	"github.com/dyike/mirage/internal/video"
)

func (s *sessionView) sampleConnectionStats(now time.Time) bool {
	if s.infoClient == s.client && !s.infoAt.IsZero() && now.Sub(s.infoAt) < time.Second {
		return false
	}
	stats := s.client.ConnectionStats()
	oldRate, oldKnown := s.inputRate, s.inputKnown
	s.sampleInputRate(now, stats)
	reading := s.currentLatencyReading(stats)
	latency := reading.text
	if s.infoClient == s.client && !s.infoAt.IsZero() && now.Sub(s.infoAt) <= 2*time.Second {
		latency += reading.changeFrom(s.infoLatencyReading)
	}
	s.infoLatencyReading = reading
	changed := stats != s.infoStats || oldRate != s.inputRate || oldKnown != s.inputKnown || latency != s.infoLatency
	s.infoLatency = latency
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
	return fmt.Sprintf("%.0f fps", s.rate)
}

type connectionDetails struct {
	protocol, transport, encoding string
	frameLatency                  string
	videoActive                   bool
	videoDecoder, hardwareDecode  string
	audioEncoding, audioDecoder   string
}

func (s *sessionView) currentFrameLatency(stats session.ConnectionStats) string {
	return s.currentLatencyReading(stats).text
}
func (s *sessionView) currentLatencyReading(stats session.ConnectionStats) latencyReading {
	r := s.screen.frameLatencyReading()
	if r.source == "" && stats.RTTSource != "" && stats.RTT >= 0 {
		return latencyReading{text: formatRTT(stats), value: stats.RTT, source: "rtt:" + stats.RTTSource}
	}
	return r
}

func (s *sessionView) connectionDetails(stats session.ConnectionStats) connectionDetails {
	latency := s.infoLatency
	if latency == "" || s.infoClient != s.client {
		latency = s.currentFrameLatency(stats)
	}
	d := connectionDetails{
		protocol: stats.Protocol, transport: stats.Transport, encoding: "Unknown",
		frameLatency: latency,
		videoDecoder: "Unknown", hardwareDecode: "Unknown", audioEncoding: "Unknown", audioDecoder: "Unknown",
	}
	if d.protocol == "" {
		d.protocol = "Unknown"
		switch s.conn.Proto {
		case connection.ProtocolRDP:
			d.protocol = "RDP"
		case connection.ProtocolMac, connection.ProtocolVNC:
			d.protocol = "RFB"
		}
	}
	if d.transport == "" {
		d.transport = "Unknown"
		switch s.conn.Proto {
		case connection.ProtocolRDP:
			d.transport = "TLS/TCP"
		case connection.ProtocolMac, connection.ProtocolVNC:
			d.transport = "TCP"
		}
	}
	if stats.Encoding != "" {
		d.encoding = stats.Encoding
		d.videoDecoder, d.hardwareDecode = "Mirage", "No"
	}
	if s.conn.Proto == connection.ProtocolRDP {
		if s.client != nil {
			if graphics, _, ok := s.client.RDPStats(); ok {
				if graphics.Encoding != "" {
					d.encoding = graphics.Encoding
					d.videoDecoder, d.hardwareDecode = "Mirage", "No"
				}
				if d.encoding == "H.264" || d.encoding == "H.264 4:4:4" {
					d.setVideoDecoder(graphics.Video)
					if graphics.UnknownDecoders > 0 || graphics.HardwareDecoders > 0 && graphics.SoftwareDecoders > 0 {
						d.hardwareDecode = "Unknown"
					}
				}
			}
			if sound, ok := s.client.RDPAudioStatus(); ok {
				d.audioEncoding, d.audioDecoder = "Pending", "Pending"
				if !sound.Enabled {
					d.audioEncoding, d.audioDecoder = "Disabled", "—"
				} else if sound.SampleRate > 0 && sound.Channels > 0 {
					d.audioEncoding, d.audioDecoder = "PCM", "Not required (PCM)"
				}
				if sound.Playback.Error != "" {
					d.audioDecoder = "Unavailable"
				}
			}
		}
		return d
	}
	if s.conn.Proto == connection.ProtocolVNC {
		d.audioEncoding, d.audioDecoder = "Not supported", "—"
		if s.client != nil {
			if wire, sound, ok := s.client.VNCAudioStatus(); ok {
				if !sound.Enabled {
					d.audioEncoding = "Disabled"
				} else if wire.Supported {
					d.audioEncoding = "Waiting for audio"
					if wire.Active {
						d.audioEncoding, d.audioDecoder = "PCM · 48 kHz stereo", "Not required (PCM)"
					}
					if sound.Playback.Error != "" {
						d.audioDecoder = "Unavailable: " + sound.Playback.Error
					}
				}
			}
		}
		if stats.Encoding == "H.264" || stats.Encoding == "HEVC" {
			d.videoActive = true
			d.setVideoDecoder(stats.Video)
		}
		return d
	}
	d.videoActive = (s.screen != nil && s.screen.video || s.media.State == "Video active") && s.media.Fallback == ""
	if d.videoActive {
		d.transport = "SRTP/UDP · TCP control"
		d.encoding = "Pending"
		if s.media.Video.Codec != "" {
			d.encoding = s.media.Video.Codec
		}
		d.setVideoDecoder(s.media.Video)
	} else if s.media.AudioState == "Receiving AAC-ELD" {
		d.transport = "TCP · SRTP/UDP audio"
	}
	if !d.videoActive && stats.Encoding == "" && (s.media.VideoError != "" || s.media.Video.Error != "") {
		d.videoDecoder = "Unavailable"
	}
	if s.conn.Proto == connection.ProtocolVNC {
		d.audioEncoding, d.audioDecoder = "Not supported", "—"
	}
	if s.conn.Proto == connection.ProtocolMac && s.media.AudioEnabled {
		d.audioEncoding, d.audioDecoder = "AAC-ELD", s.media.Playback.Decoder
		if d.audioDecoder == "" {
			d.audioDecoder = "Pending"
		}
	}
	if s.conn.Proto == connection.ProtocolMac {
		switch s.media.AudioState {
		case "Not offered by server":
			d.audioEncoding, d.audioDecoder = "Not offered", "—"
		case "Disabled by client", "Muted by client":
			d.audioEncoding, d.audioDecoder = "Disabled", "—"
		}
		if s.media.AudioError != "" || s.media.Playback.Error != "" {
			d.audioDecoder = "Unavailable"
		}
	}
	return d
}

func (d *connectionDetails) setVideoDecoder(status video.DecoderStatus) {
	d.videoDecoder, d.hardwareDecode = status.Backend, "Unknown"
	if status.Name != "" {
		d.videoDecoder = status.Name
	}
	if d.videoDecoder == "" {
		d.videoDecoder = "Pending"
		if status.Error != "" {
			d.videoDecoder = "Unavailable"
		}
	}
	if status.HardwareKnown {
		d.hardwareDecode = "No"
		if status.Hardware {
			d.hardwareDecode = "Yes"
			if status.ZeroCopy {
				d.hardwareDecode = "Yes · zero-copy"
			}
		}
	}
}

type connectionInfoField struct {
	name, label, value string
}

// The panel and clipboard use the same short report, without internal diagnostics.
func (s *sessionView) connectionInfoFields(stats session.ConnectionStats) []connectionInfoField {
	d := s.connectionDetails(stats)
	resolution := "Unknown"
	if s.size.X > 0 && s.size.Y > 0 {
		resolution = fmt.Sprintf("%d × %d", s.size.X, s.size.Y)
	}
	fields := []connectionInfoField{
		{"Stream encoding", "Video encoding", d.encoding},
		{"Connection protocol", "Protocol", d.protocol},
		{"Connection transport", "Transport", d.transport},
		{"Receive bitrate", "Bitrate", formatBitrate(s.bitrate)},
		{"Connection resolution", "Resolution", resolution},
		{"Connection FPS", "Frame rate", s.frameRateDescription()},
		{"Picture latency", "Frame latency", d.frameLatency},
		{"Audio encoding", "Audio encoding", d.audioEncoding},
		{"Video decoder", "Video decoder", d.videoDecoder},
		{"Audio decoder", "Audio decoder", d.audioDecoder},
		{"Hardware decode", "Hardware decode", d.hardwareDecode},
	}
	if s.conn.Proto == connection.ProtocolVNC {
		fields = append(fields, connectionInfoField{"VNC video status", "Video status", s.vncVideoStatus(stats)})
		if s.desktop != nil {
			fields = append(fields, connectionInfoField{"Remote display count", "Displays", fmt.Sprint(len(s.desktop.Screens))})
		}
	}
	return fields
}

func (s *sessionView) vncVideoStatus(stats session.ConnectionStats) string {
	if stats.Video.Error != "" {
		codec := stats.Video.Codec
		if codec == "" {
			codec = "H.264"
		}
		return codec + " decoding unavailable: " + stats.Video.Error
	}
	if stats.Encoding == "H.264" || stats.Encoding == "HEVC" {
		if stats.Video.HardwareKnown && stats.Video.Hardware {
			return stats.Encoding + " hardware decoding active"
		}
		return stats.Encoding + " received; verifying hardware decoding"
	}
	if stats.H264Requested {
		if stats.Encoding == "" {
			return "H.264 requested; waiting for the server"
		}
		return "H.264 requested; server sent " + stats.Encoding + ". Check server GPU capture and encoding."
	}
	if s.conn.Quality == connection.QualityClear {
		return "Lossless mode uses image encoding"
	}
	return "H.264 capability not yet confirmed"
}

func formatRTT(stats session.ConnectionStats) string {
	if stats.RTTSource == "" || stats.RTT < 0 {
		return "Not available"
	}
	if stats.RTT < time.Millisecond {
		return "<1 ms · " + stats.RTTSource + " RTT"
	}
	ms := float64(stats.RTT) / float64(time.Millisecond)
	if ms < 10 {
		return fmt.Sprintf("%.1f ms · %s RTT", ms, stats.RTTSource)
	}
	return fmt.Sprintf("%.0f ms · %s RTT", ms, stats.RTTSource)
}
