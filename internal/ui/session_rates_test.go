package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
)

func TestSessionRatesUseRecentBytesAndElapsedTime(t *testing.T) {
	start := time.Unix(1000, 0)
	s := &sessionView{}
	if s.updateRates(start, 50, 9_000_000) || s.bitrate != 0 {
		t.Fatal("initial sample counted preexisting traffic")
	}
	if s.updateRates(start.Add(500*time.Millisecond), 75, 10_000_000) || s.rateBytes != 9_000_000 {
		t.Fatal("partial interval changed the sampling baseline")
	}
	if !s.updateRates(start.Add(2*time.Second), 150, 12_000_000) || s.bitrate != 12_000_000 || s.rate != 50 {
		t.Fatalf("incorrect bit/s or FPS over a delayed sample: bitrate=%v fps=%v", s.bitrate, s.rate)
	}
	if !s.updateRates(start.Add(3*time.Second), 150, 12_000_000) || s.bitrate != 0 || s.rate != 0 {
		t.Fatal("idle desktop kept a stale bitrate")
	}
	if s.updateRates(start.Add(4*time.Second), 150, 12_000_000) {
		t.Fatal("unchanged idle statistics requested a redraw")
	}
	// Defensively handle a replaced/reset counter without negative rates.
	s.updateRates(start.Add(5*time.Second), 0, 0)
	if s.rate != 0 || s.bitrate != 0 {
		t.Fatal("reset counters produced negative rates")
	}
	if !s.updateRates(start.Add(6*time.Second), 30, 125_000) || s.bitrate != 1_000_000 {
		t.Fatal("sampling did not recover after a counter reset")
	}
}

func TestFormatBitrate(t *testing.T) {
	for _, tc := range []struct {
		bits float64
		want string
	}{{0, "0 kbps"}, {32_000, "32 kbps"}, {999_000, "999 kbps"}, {1_000_000, "1.00 Mbps"}, {12_345_678, "12.35 Mbps"}, {-1, "0 kbps"}} {
		if got := formatBitrate(tc.bits); got != tc.want {
			t.Errorf("formatBitrate(%v) = %q, want %q", tc.bits, got, tc.want)
		}
	}
}

func TestReceiveBitrateLivesInInfoPanelAtTabletAndCompactSizes(t *testing.T) {
	for _, size := range []image.Point{{1194, 834}, {834, 1194}, {390, 600}, {600, 430}} {
		s, h := toolbarHarness(t, 1)
		h.size = size
		s.bitrate, s.rate = 12_340_000, 60
		h.frame()
		if hasSessionControl(h, "Receive bitrate") {
			t.Fatal("bitrate leaked outside the collapsed information panel")
		}
		if hasSessionControl(h, "Show toolbar") {
			tapToolbarControl(t, h, "Show toolbar")
		}
		tapToolbarControl(t, h, "Show connection information")
		card := h.control(t, "Connection information", semantic.Unknown)
		metric := h.control(t, "Receive bitrate", semantic.Unknown)
		if !metric.In(card) || !card.In(image.Rectangle{Max: size}) {
			t.Fatalf("size %v: bitrate clipped or outside information panel: %v in %v", size, metric, card)
		}
		if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
			t.Fatal("information panel sent input to the remote")
		}
	}
}
