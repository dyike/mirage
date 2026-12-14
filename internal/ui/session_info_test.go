package ui

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/pkg/media/audio"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"github.com/dyike/mirage/internal/session"
	"github.com/dyike/mirage/pkg/media/video"
)

func TestVNCVideoStatusDistinguishesServerChoiceFromDecoderFailure(t *testing.T) {
	s := &sessionView{conn: connection.Profile{Proto: connection.ProtocolVNC}}
	stats := session.ConnectionStats{Encoding: "Tight", H264Requested: true}
	if got := s.vncVideoStatus(stats); !strings.Contains(got, "server sent Tight") {
		t.Fatal(got)
	}
	stats.Video.Error = "decoder timed out"
	if got := s.vncVideoStatus(stats); !strings.Contains(got, "decoder timed out") || strings.Contains(got, "server sent") {
		t.Fatal(got)
	}
	stats.Video = video.DecoderStatus{HardwareKnown: true, Hardware: true}
	stats.Encoding = "H.264"
	if got := s.vncVideoStatus(stats); got != "H.264 hardware decoding active" {
		t.Fatal(got)
	}
	stats = session.ConnectionStats{H264Requested: true}
	if got := s.vncVideoStatus(stats); !strings.Contains(got, "waiting for the server") {
		t.Fatal(got)
	}
}

func TestInfoKeepsOnlyRequestedFieldsAndObservedDecoderState(t *testing.T) {
	for _, hardware := range []struct {
		known, enabled bool
		want           string
	}{{false, true, "Unknown"}, {true, true, "Yes"}, {true, false, "No"}} {
		s, _ := toolbarHarness(t, 1)
		s.conn.Proto = connection.ProtocolMac
		s.media = rfb.MediaDiagnostics{State: "Video active", AudioEnabled: true,
			Video:    video.DecoderStatus{Codec: "HEVC", Backend: "MediaCodec", Name: "c2.vendor.hevc.decoder", HardwareKnown: hardware.known, Hardware: hardware.enabled},
			Playback: audio.PlaybackStatus{Decoder: "c2.android.aac.decoder"}}
		fields := s.connectionInfoFields(session.ConnectionStats{})
		if len(fields) != 11 {
			t.Fatal("unexpected fields in the concise report", fields)
		}
		values := make(map[string]string)
		for _, field := range fields {
			if _, duplicate := values[field.label]; duplicate {
				t.Fatal("duplicate information row", field.label)
			}
			values[field.label] = field.value
		}
		for label, want := range map[string]string{
			"Video Encoder": "HEVC", "Audio Encoder": "AAC-ELD",
			"Video Decoder": "c2.vendor.hevc.decoder", "Audio Decoder": "c2.android.aac.decoder", "Hardware Decode": hardware.want,
		} {
			if values[label] != want {
				t.Fatalf("%s = %q, want %q", label, values[label], want)
			}
		}
	}
}

func TestVideoDecoderNameFallsBackToBackendWhenUnavailable(t *testing.T) {
	var details connectionDetails
	details.setVideoDecoder(video.DecoderStatus{Backend: "MediaCodec"})
	if details.videoDecoder != "MediaCodec" || details.hardwareDecode != "Unknown" {
		t.Fatal("missing component name lost the observed backend", details)
	}
}

func TestInfoReportsObservedZeroCopy(t *testing.T) {
	var details connectionDetails
	details.setVideoDecoder(video.DecoderStatus{HardwareKnown: true, Hardware: true, ZeroCopy: true})
	if details.hardwareDecode != "Yes · zero-copy" {
		t.Fatal("zero-copy status is hidden", details)
	}
	details.setVideoDecoder(video.DecoderStatus{HardwareKnown: true, Hardware: true})
	if details.hardwareDecode != "Yes" {
		t.Fatal("CPU readback was labelled zero-copy", details)
	}
}

func TestRDPBitmapInformationReportsItsObservedSoftwarePath(t *testing.T) {
	for _, encoding := range []string{"Raw", "Planar", "Interleaved RLE"} {
		s := &sessionView{conn: connection.Profile{Proto: connection.ProtocolRDP}, screen: newScreen()}
		details := s.connectionDetails(session.ConnectionStats{Protocol: "RDP", Transport: "TLS/TCP", Encoding: encoding})
		if details.encoding != encoding || details.videoDecoder != "Mirage" || details.hardwareDecode != "No" {
			t.Fatalf("RDP bitmap metadata is missing: %+v", details)
		}
	}
}

func TestMissingCapabilitiesDoNotInventCodecOrHardwareState(t *testing.T) {
	for _, protocol := range []string{connection.ProtocolMac, connection.ProtocolRDP, connection.ProtocolVNC} {
		s := &sessionView{conn: connection.Profile{Proto: protocol}, screen: newScreen()}
		d := s.connectionDetails(session.ConnectionStats{})
		if d.encoding != "Unknown" || d.videoDecoder != "Unknown" || d.hardwareDecode != "Unknown" {
			t.Fatalf("%s: missing metadata became an observed decoder: %+v", protocol, d)
		}
		if d.frameLatency != "Unavailable" {
			t.Fatal("missing timing data became numeric latency", d.frameLatency)
		}
	}
	s := &sessionView{conn: connection.Profile{Proto: connection.ProtocolMac}, screen: newScreen(),
		media: rfb.MediaDiagnostics{State: "Receiving video", VideoError: "unsupported codec", AudioState: "Not offered by server"}}
	d := s.connectionDetails(session.ConnectionStats{Protocol: "RFB 3.889", Transport: "TCP"})
	if d.videoDecoder != "Unavailable" || d.hardwareDecode != "Unknown" || d.audioEncoding != "Not offered" {
		t.Fatal("unsupported media appeared to be active", d)
	}
	// After a supported RFB picture arrives, report its actual software path,
	// without retaining a failed platform decoder or its codec.
	s.media.Video = video.DecoderStatus{Codec: "HEVC", Backend: "MediaCodec", HardwareKnown: true, Hardware: true}
	s.media.Fallback = "unsupported video decoder"
	d = s.connectionDetails(session.ConnectionStats{Encoding: "ZRLE"})
	if d.encoding != "ZRLE" || d.videoDecoder != "Mirage" || d.hardwareDecode != "No" || d.videoActive {
		t.Fatal("fallback retained the unavailable video decoder", d)
	}
}

func TestAudioInformationDistinguishesDisabledFailedAndUnknown(t *testing.T) {
	for _, tc := range []struct {
		media             rfb.MediaDiagnostics
		encoding, decoder string
	}{
		{rfb.MediaDiagnostics{}, "Unknown", "Unknown"},
		{rfb.MediaDiagnostics{AudioEnabled: true}, "AAC-ELD", "Pending"},
		{rfb.MediaDiagnostics{AudioEnabled: true, AudioState: "Disabled by client"}, "Disabled", "—"},
		{rfb.MediaDiagnostics{AudioState: "Not offered by server"}, "Not offered", "—"},
		{rfb.MediaDiagnostics{AudioEnabled: true, Playback: audio.PlaybackStatus{Decoder: "MediaCodec", Error: "unsupported"}}, "AAC-ELD", "Unavailable"},
	} {
		s := &sessionView{conn: connection.Profile{Proto: connection.ProtocolMac}, screen: newScreen(), media: tc.media}
		d := s.connectionDetails(session.ConnectionStats{})
		if d.audioEncoding != tc.encoding || d.audioDecoder != tc.decoder {
			t.Fatalf("audio information misrepresented capability: %+v", d)
		}
	}
}

func TestPhoneInfoShowsAllEssentialMetricsWithoutScrolling(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{390, 600}, {320, 640}, {430, 932}} {
			for _, edge := range []toolbarEdge{toolbarTop, toolbarRight, toolbarBottom, toolbarLeft} {
				t.Run(fmt.Sprintf("%v/%v/%dx", size, edge, density), func(t *testing.T) {
					s, h := retentionHarness(t, density)
					s.conn.Proto = connection.ProtocolMac
					s.barEdge, s.showInfo = edge, true
					s.infoAt = time.Now()
					s.infoStats = session.ConnectionStats{Protocol: "RFB 3.889", Transport: "TCP", RTT: 23 * time.Millisecond, RTTSource: "TCP"}
					s.media = rfb.MediaDiagnostics{State: "Video active", AudioEnabled: true,
						Video:    video.DecoderStatus{Codec: "HEVC", Backend: "MediaCodec", Name: "c2.exynos.hevc.decoder"},
						Playback: audio.PlaybackStatus{Decoder: "c2.android.aac.decoder"}}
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
					for _, text := range []string{"HEVC", "RFB 3.889", "SRTP/UDP · TCP control", "12.34 Mbps", "Unavailable", "c2.exynos.hevc.decoder", "c2.android.aac.decoder"} {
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
	if !s.inputKnown || s.inputRate != 60 || s.frameRateDescription() != "24 fps" {
		t.Fatalf("input/output rates were conflated: %v %v %q", s.inputKnown, s.inputRate, s.frameRateDescription())
	}
	s.sampleInputRate(start.Add(3*time.Second), session.ConnectionStats{})
	if s.inputKnown || s.frameRateDescription() != "24 fps" {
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
	if details.encoding != "ZRLE" || details.transport != "TCP" || details.videoActive || details.frameLatency != "Unavailable" {
		t.Fatal(details)
	}
}

func TestFormatRTT(t *testing.T) {
	for _, tc := range []struct {
		stats session.ConnectionStats
		want  string
	}{
		{session.ConnectionStats{}, "Not available"},
		{session.ConnectionStats{RTT: 500 * time.Microsecond, RTTSource: "TCP"}, "<1 ms · TCP RTT"},
		{session.ConnectionStats{RTT: 2500 * time.Microsecond, RTTSource: "TCP"}, "2.5 ms · TCP RTT"},
		{session.ConnectionStats{RTT: 35 * time.Millisecond, RTTSource: "RDP average"}, "35 ms · RDP average RTT"},
	} {
		if got := formatRTT(tc.stats); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}

func TestInfoShowsFrameLatencyForEveryProtocolAndQuality(t *testing.T) {
	for _, protocol := range []string{connection.ProtocolMac, connection.ProtocolVNC, connection.ProtocolRDP} {
		for _, quality := range []string{connection.QualityAuto, connection.QualitySmooth, connection.QualityClear} {
			t.Run(protocol+"/"+quality, func(t *testing.T) {
				s, h := retentionHarness(t, 1)
				s.conn.Proto, s.conn.Quality, s.showInfo = protocol, quality, true
				s.infoAt = time.Now()
				s.infoStats = session.ConnectionStats{RTT: 23 * time.Millisecond, RTTSource: "TCP"}
				h.size = image.Pt(390, 600)
				h.frame()
				if hasSessionControl(h, "Show toolbar") {
					tapToolbarControl(t, h, "Show toolbar")
				}
				card := h.control(t, "Connection information", semantic.Unknown)
				if !h.control(t, "Picture latency", semantic.Unknown).In(card) || !hasSessionControl(h, "Unavailable") {
					t.Fatal("picture latency availability is missing or clipped")
				}
				// Missing samples must clear the old reading, not retain it.
				s.infoStats = session.ConnectionStats{}
				h.frame()
				if hasSessionControl(h, "23 ms · TCP RTT") || !hasSessionControl(h, "Unavailable") {
					t.Fatal("unavailable RTT retained the previous sample")
				}
			})
		}
	}
}

func TestFrameLatencyDoesNotSubstituteNetworkRTT(t *testing.T) {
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
				if details.frameLatency != "Unavailable" {
					t.Fatal("network RTT was substituted for picture latency", details)
				}
				if size.Y >= 300 && !hasSessionControl(h, "Unavailable") {
					t.Fatal("missing picture timing was not identified")
				}
				if hasSessionControl(h, "Network RTT") {
					t.Fatal("RTT still has a separate row")
				}
				report := s.connectionInfoText()
				if !strings.Contains(report, "Latency: Unavailable") || strings.Contains(report, "Network RTT:") {
					t.Fatal("copied report conflated partial and complete latency", report)
				}
			})
		}
	}
}

func TestFrameLatencyPrefersCalibratedPictureOverRTT(t *testing.T) {
	s := &sessionView{screen: newScreen()}
	stats := session.ConnectionStats{RTT: 23 * time.Millisecond, RTTSource: "TCP"}
	s.screen.frameDelayKnown = true
	s.screen.frameDelay = 45 * time.Millisecond
	s.screen.frameClockError = 3 * time.Millisecond
	if got := s.connectionDetails(stats).frameLatency; got != "45 ms" {
		t.Fatal("RTT replaced measured picture latency", got)
	}
	s.screen.frameDelayKnown = false
	s.screen.frameClockUnverified = true
	if got := s.connectionDetails(stats).frameLatency; got != "Unavailable" {
		t.Fatal("unverified clock produced a numeric delay", got)
	}
	stats.RTT = -time.Millisecond
	if got := s.connectionDetails(stats).frameLatency; got != "Unavailable" {
		t.Fatal("invalid RTT became a latency sample", got)
	}
}

func TestVNCVideoUsesObservedHardwareAndTCP(t *testing.T) {
	s := &sessionView{conn: connection.Profile{Proto: connection.ProtocolVNC}, screen: newScreen()}
	d := s.connectionDetails(session.ConnectionStats{Encoding: "H.264", Transport: "TCP", Video: video.DecoderStatus{Codec: "H.264", Name: "vah264dec", HardwareKnown: true, Hardware: true}})
	if d.transport != "TCP" || !d.videoActive || d.hardwareDecode != "Yes" || d.audioEncoding != "Not supported" {
		t.Fatalf("incorrect VNC video details: %+v", d)
	}
	d = s.connectionDetails(session.ConnectionStats{Encoding: "Tight", Transport: "TCP", Video: video.DecoderStatus{HardwareKnown: true, Hardware: true}})
	if d.videoActive || d.hardwareDecode != "No" {
		t.Fatalf("stale hardware status: %+v", d)
	}
}

func TestVNCHEVCDetailsUseObservedDecoder(t *testing.T) {
	s := &sessionView{conn: connection.Profile{Proto: connection.ProtocolVNC}, screen: newScreen()}
	for _, tc := range []struct {
		known, hardware, zeroCopy bool
		want                      string
	}{
		{true, true, false, "Yes"}, {true, true, true, "Yes · zero-copy"}, {true, false, false, "No"}, {false, false, false, "Unknown"},
	} {
		stats := session.ConnectionStats{Encoding: "HEVC", Transport: "TCP", H264Requested: true, Video: video.DecoderStatus{Codec: "HEVC", Backend: "MediaCodec", Name: "c2.exynos.hevc.decoder", HardwareKnown: tc.known, Hardware: tc.hardware, ZeroCopy: tc.zeroCopy}}
		d := s.connectionDetails(stats)
		if !d.videoActive || d.encoding != "HEVC" || d.videoDecoder != "c2.exynos.hevc.decoder" || d.hardwareDecode != tc.want || d.transport != "TCP" {
			t.Fatalf("incorrect HEVC details: %+v", d)
		}
		if tc.hardware && s.vncVideoStatus(stats) != "HEVC hardware decoding active" {
			t.Fatal(s.vncVideoStatus(stats))
		}
		stats.Encoding = "Tight"
		d = s.connectionDetails(stats)
		if d.videoActive || d.hardwareDecode != "No" || d.videoDecoder != "Mirage" {
			t.Fatalf("retained stale HEVC decoder after fallback: %+v", d)
		}
	}
}
