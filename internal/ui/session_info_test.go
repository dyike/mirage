package ui

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
	"github.com/dyike/mirage/internal/session"
	"github.com/dyike/mirage/internal/video"
)

func TestPhoneInfoShowsAllEssentialMetricsWithoutScrolling(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{390, 600}, {320, 640}, {430, 932}} {
			for _, edge := range []toolbarEdge{toolbarTop, toolbarRight, toolbarBottom, toolbarLeft} {
				t.Run(fmt.Sprintf("%v/%v/%dx", size, edge, density), func(t *testing.T) {
					s, h := retentionHarness(t, density)
					s.barEdge, s.showInfo = edge, true
					s.infoAt = time.Now()
					s.infoStats = session.ConnectionStats{Protocol: "RFB 3.889", Transport: "TCP", RTT: 23 * time.Millisecond, RTTSource: "TCP"}
					s.media = rfb.MediaDiagnostics{State: "Video active", Video: video.DecoderStatus{Codec: "HEVC", Backend: "MediaCodec"}}
					s.bitrate = 12_340_000
					h.size = size.Mul(density)
					h.frame()
					if hasSessionControl(h, "Show toolbar") {
						tapToolbarControl(t, h, "Show toolbar")
					}
					card := h.control(t, "Connection information", semantic.Unknown)
					for _, name := range []string{"Stream encoding", "Connection protocol", "Connection transport", "Receive bitrate", "Picture latency", "Connection FPS"} {
						metric := h.control(t, name, semantic.Unknown)
						if metric.Empty() || !metric.In(card) {
							t.Fatalf("%s is clipped: %v in %v", name, metric, card)
						}
					}
					for _, text := range []string{"HEVC · MediaCodec", "RFB 3.889", "SRTP/UDP · TCP control", "12.34 Mbps", "Not measured"} {
						if !hasSessionControl(h, text) {
							t.Fatalf("missing live metric %q", text)
						}
					}
					assertRemoteKeyboardOpen(t, s, h)
				})
			}
		}
	}
}

func TestVideoInputRateUsesRecentCompleteFrames(t *testing.T) {
	start := time.Unix(1000, 0)
	s := &sessionView{infoAt: start, infoStats: session.ConnectionStats{VideoFrames: 100, VideoFramesKnown: true}, rate: 24}
	s.sampleInputRate(start.Add(2*time.Second), session.ConnectionStats{VideoFrames: 220, VideoFramesKnown: true})
	if !s.inputKnown || s.inputRate != 60 || s.frameRateDescription() != "60 in · 24 out" {
		t.Fatalf("input/output rates were conflated: %v %v %q", s.inputKnown, s.inputRate, s.frameRateDescription())
	}
	s.sampleInputRate(start.Add(3*time.Second), session.ConnectionStats{})
	if s.inputKnown || s.frameRateDescription() != "24 output" {
		t.Fatal("fallback retained stale video input FPS")
	}
	s.sampleInputRate(start.Add(3*time.Second), session.ConnectionStats{VideoFrames: 5, VideoFramesKnown: true})
	if s.inputKnown {
		t.Fatal("restarted stream produced a negative or invented frame rate")
	}
	// No new access units during an interval means idle, not a fixed 30/60 fps.
	s.sampleInputRate(start.Add(time.Second), session.ConnectionStats{VideoFrames: 100, VideoFramesKnown: true})
	if !s.inputKnown || s.inputRate != 0 {
		t.Fatal("idle input retained an active rate")
	}
}

func TestInfoFallbackUsesPictureEncodingAndControlTransport(t *testing.T) {
	s, _ := toolbarHarness(t, 1)
	s.conn.Proto = connection.ProtocolMac
	s.media = rfb.MediaDiagnostics{State: "Video active", Fallback: "stream stopped", Video: video.DecoderStatus{Codec: "HEVC"}}
	s.screen.video = true
	details := s.connectionDetails(session.ConnectionStats{Protocol: "RFB 3.889", Transport: "TCP", Encoding: "ZRLE"})
	if details.encoding != "RFB · ZRLE" || details.transport != "TCP" || details.videoActive || details.pictureLatency != "Not measured" || details.networkRTT != "Not available" {
		t.Fatal(details)
	}
}

func TestFormatRTT(t *testing.T) {
	for _, tc := range []struct {
		stats session.ConnectionStats
		want  string
	}{
		{session.ConnectionStats{}, "Not available"},
		{session.ConnectionStats{RTT: 500 * time.Microsecond, RTTSource: "TCP"}, "<1 ms · TCP"},
		{session.ConnectionStats{RTT: 2500 * time.Microsecond, RTTSource: "TCP"}, "2.5 ms · TCP"},
		{session.ConnectionStats{RTT: 35 * time.Millisecond, RTTSource: "RDP average"}, "35 ms · RDP average"},
	} {
		if got := formatRTT(tc.stats); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}

func TestPictureLatencyNeverSubstitutesTransportOrDecoderTiming(t *testing.T) {
	t.Setenv("MIRAGE_DIAGNOSTICS", "")
	for _, protocol := range []string{connection.ProtocolMac, connection.ProtocolRDP, connection.ProtocolVNC} {
		for _, size := range []image.Point{{390, 600}, {640, 160}} {
			t.Run(fmt.Sprintf("%s/%v", protocol, size), func(t *testing.T) {
				s, h := retentionHarness(t, 1)
				s.conn.Proto, s.showInfo = protocol, true
				s.infoAt = time.Now()
				s.infoStats = session.ConnectionStats{RTT: 23 * time.Millisecond, RTTSource: "TCP"}
				s.media = rfb.MediaDiagnostics{State: "Video active", Video: video.DecoderStatus{Codec: "HEVC", Backend: "MediaCodec", Conversion: "CPU YUV420 → BGRA", OutputTimeMS: 9, ConversionTimeMS: 8}}
				h.size = size
				h.frame()
				if hasSessionControl(h, "Show toolbar") {
					tapToolbarControl(t, h, "Show toolbar")
				}
				details := s.connectionDetails(s.infoStats)
				if details.pictureLatency != "Not measured" || details.networkRTT != "23 ms · TCP" {
					t.Fatal("partial timings became a picture latency", details)
				}
				if hasSessionControl(h, "23 ms · TCP") || hasSessionControl(h, "Network RTT diagnostic") {
					t.Fatal("main information card retained transport RTT as its latency metric")
				}
				if size.Y >= 300 && !hasSessionControl(h, "Not measured") {
					t.Fatal("missing end-to-end measurement was not disclosed")
				}
				report := s.connectionInfoText()
				if !strings.Contains(report, "End-to-end picture latency: Not measured") || !strings.Contains(report, "Network RTT (diagnostic only):") {
					t.Fatal("copied report conflated partial and complete latency", report)
				}
			})
		}
	}
}
