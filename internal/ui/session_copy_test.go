package ui

import (
	"fmt"
	"image"
	"io"
	"strings"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func TestSessionMessageCopiesFullTextLocally(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{1194, 834}, {390, 600}} {
			t.Run(fmt.Sprintf("%v/%dx", size, density), func(t *testing.T) {
				s, h := retentionHarness(t, density)
				h.size = size.Mul(density)
				s.notice = strings.Repeat("High-performance stream unavailable. 诊断详情\n", 40)
				h.frame()
				button := h.control(t, "Copy session message", semantic.Button)
				message := h.control(t, "Session message", semantic.Unknown)
				if !button.In(message) || button.Size() != image.Pt(36, 36).Mul(density) {
					t.Fatalf("copy control is clipped or too small: %v in %v", button, message)
				}
				tapToolbarControl(t, h, "Copy session message")
				mime, data, ok := h.router.WriteClipboard()
				if !ok || mime != "application/text" || string(data) != s.notice {
					t.Fatalf("clipboard did not contain the complete message: %q (%s)", data, mime)
				}
				if s.copied != "session-copy-message" {
					t.Fatal("copy feedback was not shown")
				}
				if len(s.screen.input.(*recordedInput).q) != 0 {
					t.Fatal("copying a local message sent remote input")
				}
				assertRemoteKeyboardOpen(t, s, h)
			})
		}
	}
}

func TestConnectionInformationCopiesOnlyCurrentEssentialFields(t *testing.T) {
	t.Setenv("MIRAGE_DIAGNOSTICS", "1")
	for _, size := range []image.Point{{1194, 834}, {390, 600}, {600, 430}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			s, h := toolbarHarness(t, 1)
			h.size = size
			s.password, s.conn.User = "private-password-must-not-copy", "private-login-must-not-copy"
			s.notice = "High-performance stream unavailable."
			s.bitrate = 1_234_000
			h.frame()
			if hasSessionControl(h, "Show toolbar") {
				tapToolbarControl(t, h, "Show toolbar")
			}
			tapToolbarControl(t, h, "Show connection information")
			card := h.control(t, "Connection information", semantic.Unknown)
			button := revealControl(t, h, "Connection information", "Copy connection information", semantic.Button)
			if !button.In(card) || button.Dx() < 36 || button.Dy() != 36 {
				t.Fatalf("copy control is clipped or too small: %v in %v", button, card)
			}
			// Internal diagnostics and messages must not leak into the short report.
			s.media = rfb.MediaDiagnostics{State: "Stopped", Fallback: "no UDP video arrived", VideoError: "decoder detail", MaxBitrate: 600_000}
			tapToolbarControl(t, h, "Copy connection information")
			_, data, ok := h.router.WriteClipboard()
			if !ok {
				t.Fatal("no local clipboard write")
			}
			for _, want := range []string{"1.23 Mbps", "Protocol: RFB", "Transport: TCP", "Video Encoder: Unknown", "Latency: Unavailable", "Audio Encoder: Unknown", "Video Decoder: Unavailable", "Hardware Decode: Unknown", "Resolution: Unknown"} {
				if !strings.Contains(string(data), want) {
					t.Fatalf("copied report is missing %q: %s", want, data)
				}
			}
			for _, secret := range []string{s.password, s.conn.User, s.notice, "no UDP video arrived", "decoder detail", "600000", "Network RTT:", "Media diagnostics", "Video profile", "Computer:"} {
				if strings.Contains(string(data), secret) {
					t.Fatalf("copied report included an unnecessary field: %s", secret)
				}
			}
			s.screen.clipboard = true
			s.screen.localClipboard(transfer.DataEvent{Open: func() io.ReadCloser {
				return io.NopCloser(strings.NewReader(string(data)))
			}})
			if len(s.screen.input.(*recordedInput).q) != 0 {
				t.Fatal("copying connection information sent remote input")
			}
		})
	}
}
