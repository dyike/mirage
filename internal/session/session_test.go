package session

import (
	"context"
	"errors"
	"image"
	"sync"
	"testing"

	"github.com/dyike/mirage/internal/clip"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

func TestMacAdaptiveDesktopUsesClientViewport(t *testing.T) {
	clearSessionEnvironment(t)
	cb := Callbacks{DisplaySize: image.Pt(2389, 1668), DisplayScale: 2}
	for _, enabled := range []bool{false, true} {
		cfg := sessionConfig(connection.Profile{Proto: connection.ProtocolMac, AdaptiveDisplay: enabled}, "", cb)
		if cfg.DynamicResolution != enabled || cfg.DesktopSize != image.Pt(2388, 1668) || cfg.DesktopScale != 200 {
			t.Fatalf("adaptive=%v: size=%v scale=%d enabled=%v", enabled, cfg.DesktopSize, cfg.DesktopScale, cfg.DynamicResolution)
		}
	}
}

func clearSessionEnvironment(t *testing.T) {
	t.Setenv("MIRAGE_VNC_HEVC", "")
	t.Helper()
	for _, name := range []string{"MIRAGE_ENCODINGS", "MIRAGE_APPLE", "MIRAGE_MEDIA", "MIRAGE_TRACE", "MIRAGE_RECORD", "MIRAGE_SCALE", "MIRAGE_INFLIGHT", "MIRAGE_DIAGNOSTICS", "MIRAGE_CONNECTION_DIAGNOSTICS", "MIRAGE_NETWORK"} {
		t.Setenv(name, "")
	}
}

func TestConnectionDiagnosticsOnlyEnableMetadataLogging(t *testing.T) {
	clearSessionEnvironment(t)
	t.Setenv("MIRAGE_CONNECTION_DIAGNOSTICS", "1")
	cfg := sessionConfig(connection.Profile{Proto: connection.ProtocolMac, Quality: connection.QualityAuto}, "synthetic-password", Callbacks{})
	if !cfg.ConnectionDiagnostics || cfg.Diagnostics || cfg.Trace != nil || cfg.Record != nil || !cfg.MediaStream || cfg.NoAudio || cfg.MuteAudio {
		t.Fatal("connection diagnostics changed playback or enabled content recording")
	}
}

func TestMediaDiagnosticsDoNotChangeQualityOrMutePlayback(t *testing.T) {
	clearSessionEnvironment(t)
	t.Setenv("MIRAGE_DIAGNOSTICS", "1")
	called := false
	config := sessionConfig(connection.Profile{Proto: connection.ProtocolMac, Quality: connection.QualityAuto}, "", Callbacks{OnMediaDiagnostics: func(rfb.MediaDiagnostics) { called = true }})
	if !config.Diagnostics || !config.MediaStream || config.MuteAudio || config.NoAudio || config.Trace != nil || config.Record != nil {
		t.Fatal("diagnostic mode altered media behavior or enabled payload recording")
	}
	config.OnMediaDiagnostics(rfb.MediaDiagnostics{})
	if !called {
		t.Fatal("diagnostics callback not forwarded")
	}
}

func TestSessionConfigurationPreservesProtocolAndQuality(t *testing.T) {
	clearSessionEnvironment(t)
	for _, test := range []struct {
		protocol, quality string
		apple, media      bool
	}{
		{protocol: connection.ProtocolMac, quality: connection.QualityAuto, apple: true, media: true},
		{protocol: connection.ProtocolMac, quality: connection.QualitySmooth, apple: true},
		{protocol: connection.ProtocolMac, quality: connection.QualityClear, apple: true},
		{protocol: connection.ProtocolVNC, quality: connection.QualityAuto},
		{protocol: connection.ProtocolVNC, quality: connection.QualitySmooth},
		{protocol: connection.ProtocolVNC, quality: connection.QualityClear},
	} {
		t.Run(test.protocol+"/"+test.quality, func(t *testing.T) {
			var lock sync.Mutex
			config := sessionConfig(connection.Profile{Proto: test.protocol, Quality: test.quality, User: "tester"}, "test-secret", Callbacks{FramebufferLock: &lock})
			if config.Apple != test.apple || config.MediaStream != test.media || config.FramebufferLock != &lock || config.Password != "test-secret" {
				t.Fatal("session configuration changed during extraction")
			}
			if config.Username != "tester" {
				t.Fatal("account username was not forwarded to RFB authentication")
			}
			if test.quality == connection.QualityClear {
				if config.Encodings != nil {
					t.Fatal("clear quality did not retain default lossless encodings")
				}
			} else if test.protocol == connection.ProtocolVNC {
				if len(config.Encodings) < 2 || config.Encodings[0] != rfb.EncMirageHEVC || config.Encodings[1] != rfb.EncH264 {
					t.Fatal("VNC should prefer HEVC with H.264 fallback")
				}
				for _, enc := range config.Encodings {
					if enc == rfb.EncAppleRGB555 {
						t.Fatal("Apple encoding advertised to VNC")
					}
				}
			} else if len(config.Encodings) == 0 || config.Encodings[0] != rfb.EncAppleRGB555 {
				t.Fatal("smooth encoding preference was lost")
			}
		})
	}
}

func TestSessionEnvironmentAndClipboard(t *testing.T) {
	clearSessionEnvironment(t)
	t.Setenv("MIRAGE_ENCODINGS", "0x10, 0")
	t.Setenv("MIRAGE_APPLE", "0")
	t.Setenv("MIRAGE_MEDIA", "0")
	t.Setenv("MIRAGE_SCALE", "0.5")
	t.Setenv("MIRAGE_INFLIGHT", "3")
	called := false
	callbacks := Callbacks{OnCutText: func(string) { called = true }}
	profile := connection.Profile{Proto: connection.ProtocolMac, Quality: connection.QualityAuto}
	config := sessionConfig(profile, "", callbacks)
	if config.Apple || config.MediaStream || config.AppleScale != 0.5 || config.InFlight != 3 || len(config.Encodings) != 2 || config.Encodings[0] != 16 {
		t.Fatal("environment overrides changed")
	}
	if config.OnCutText != nil {
		t.Fatal("disabled clipboard registered a callback")
	}
	profile.Clip = true
	config = sessionConfig(profile, "", callbacks)
	config.OnCutText("synthetic text")
	if !called {
		t.Fatal("clipboard callback was not forwarded")
	}
}

func TestRichClipboardOnlyForMacHighPerformanceWithSharing(t *testing.T) {
	clearSessionEnvironment(t)
	for _, protocol := range []string{connection.ProtocolMac, connection.ProtocolVNC, connection.ProtocolRDP} {
		for _, quality := range []string{connection.QualityAuto, connection.QualitySmooth, connection.QualityClear} {
			for _, sharing := range []bool{false, true} {
				cfg := sessionConfig(connection.Profile{Proto: protocol, Quality: quality, Clip: sharing}, "", Callbacks{OnClipboard: func(clip.Content) {}})
				want := protocol == connection.ProtocolMac && quality == connection.QualityAuto && sharing
				if (cfg.OnClipboard != nil) != want {
					t.Fatalf("rich clipboard enabled incorrectly for %s/%s sharing=%v", protocol, quality, sharing)
				}
			}
		}
	}
	t.Setenv("MIRAGE_MEDIA", "0")
	cfg := sessionConfig(connection.Profile{Proto: connection.ProtocolMac, Quality: connection.QualityAuto, Clip: true}, "", Callbacks{OnClipboard: func(clip.Content) {}})
	if cfg.OnClipboard != nil {
		t.Fatal("media override enabled rich clipboard")
	}
}

func TestUnsupportedProtocolDoesNotDial(t *testing.T) {
	client, err := Dial(context.Background(), connection.Profile{Proto: "unknown", Host: "unused.invalid"}, "", Callbacks{})
	if client != nil || !errors.Is(err, ErrUnsupportedProtocol) {
		t.Fatalf("unexpected unsupported protocol result: %v", err)
	}
}

func TestVideoPresetsOnlyTuneMacStreaming(t *testing.T) {
	clearSessionEnvironment(t)
	for _, tc := range []struct {
		preset string
		limit  uint64
	}{
		{"", 0}, {connection.VideoAuto, 0}, {"unknown", 0},
		{connection.VideoHigh, 20_000_000}, {connection.VideoBalanced, 8_000_000}, {connection.VideoLowData, 3_000_000},
	} {
		for _, quality := range []string{connection.QualityAuto, connection.QualitySmooth, connection.QualityClear} {
			for _, protocol := range []string{connection.ProtocolMac, connection.ProtocolVNC} {
				profile := connection.Profile{Proto: protocol, Quality: quality, VideoPreset: tc.preset}
				config := sessionConfig(profile, "", Callbacks{})
				want := uint64(0)
				if protocol == connection.ProtocolMac && quality == connection.QualityAuto {
					want = tc.limit
				}
				if config.MediaMaxBitrate != want {
					t.Fatalf("%s/%s/%s: limit %d, want %d", protocol, quality, tc.preset, config.MediaMaxBitrate, want)
				}
			}
		}
	}
}

func TestVNCHEVCOptOutAndEncodingOverride(t *testing.T) {
	clearSessionEnvironment(t)
	profile := connection.Profile{Proto: connection.ProtocolVNC, Quality: connection.QualityAuto}
	t.Setenv("MIRAGE_VNC_HEVC", "0")
	cfg := sessionConfig(profile, "", Callbacks{})
	if len(cfg.Encodings) == 0 || cfg.Encodings[0] != rfb.EncH264 {
		t.Fatal("HEVC opt-out should retain H.264")
	}
	for _, enc := range cfg.Encodings {
		if enc == rfb.EncMirageHEVC {
			t.Fatal("HEVC advertised after opt-out")
		}
	}
	t.Setenv("MIRAGE_VNC_HEVC", "1")
	t.Setenv("MIRAGE_ENCODINGS", "16,0")
	cfg = sessionConfig(profile, "", Callbacks{})
	if len(cfg.Encodings) != 2 || cfg.Encodings[0] != rfb.EncZRLE || cfg.Encodings[1] != rfb.EncRaw {
		t.Fatal("explicit encodings overridden by HEVC preference")
	}
}
