package ui

import (
	"fmt"
	"image"
	"io"
	"strings"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/mirage/internal/rfb"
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

func TestConnectionInformationCopiesCurrentDiagnosticsAtCompactSizes(t *testing.T) {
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
			button := h.control(t, "Copy connection information", semantic.Button)
			if !button.In(card) || button.Size() != image.Pt(36, 36) {
				t.Fatalf("copy control is clipped or too small: %v in %v", button, card)
			}
			// These fields are normally hidden unless diagnostics are enabled.
			// Copy must read them at click time, rather than cache the old report.
			s.media = rfb.MediaDiagnostics{State: "Stopped", Fallback: "no UDP video arrived", VideoError: "decoder detail", MaxBitrate: 600_000}
			tapToolbarControl(t, h, "Copy connection information")
			_, data, ok := h.router.WriteClipboard()
			if !ok {
				t.Fatal("no local clipboard write")
			}
			for _, want := range []string{s.notice, "no UDP video arrived", "decoder detail", "600000", "1.23 Mbps", "Protocol: RFB", "Transport: TCP", "Encoding: RFB", "End-to-end picture latency: Not measured", "Network RTT (diagnostic only): Not available"} {
				if !strings.Contains(string(data), want) {
					t.Fatalf("copied report is missing %q: %s", want, data)
				}
			}
			for _, secret := range []string{s.password, s.conn.User} {
				if strings.Contains(string(data), secret) {
					t.Fatal("copied report included a credential")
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
