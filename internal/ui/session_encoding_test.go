package ui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"github.com/dyike/mirage/internal/session"
	"github.com/dyike/mirage/pkg/media/video"
)

func TestProtocolLeadsInformationAtCompactSizes(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{1194, 834}, {390, 600}, {600, 280}, {640, 160}, {320, 220}} {
			for _, codec := range []string{"H.264", "HEVC"} {
				t.Run(fmt.Sprintf("%s/%v/%dx", codec, size, density), func(t *testing.T) {
					s, h := retentionHarness(t, density)
					s.media = rfb.MediaDiagnostics{State: "Video active", Video: video.DecoderStatus{Codec: codec, Backend: "MediaCodec"}}
					h.size = size.Mul(density)
					h.frame()
					if hasSessionControl(h, "Show toolbar") {
						tapToolbarControl(t, h, "Show toolbar")
					}
					revealControl(t, h, "Session controls", "Show connection information", semantic.Button)
					tapToolbarControl(t, h, "Show connection information")
					card := h.control(t, "Connection information", semantic.Unknown)
					protocol := h.control(t, "Connection protocol", semantic.Unknown)
					if !protocol.In(card) || protocol.Dy() < 12*density {
						t.Fatalf("protocol is clipped or missing: protocol=%v card=%v", protocol, card)
					}
					fields := s.connectionInfoFields(s.infoStats)
					if fields[6].label != "Video Encoder" || fields[6].value != codec {
						t.Fatal("video encoder lost its requested position or value", fields[6])
					}
					if !card.In(h.control(t, "Session toolbar", semantic.Unknown)) || card.Overlaps(h.control(t, "Keyboard extensions", semantic.Unknown)) {
						t.Fatal("encoding card covers toolbar or keyboard")
					}
					assertRemoteKeyboardOpen(t, s, h)
				})
			}
		}
	}
}

func TestCompactEncodingDoesNotReportStaleVideoCodecAfterFallback(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.conn.Proto = connection.ProtocolMac
	s.infoAt = time.Now()
	s.infoStats = session.ConnectionStats{Protocol: "RFB 3.889", Transport: "TCP", Encoding: "ZRLE"}
	s.media = rfb.MediaDiagnostics{State: "Video active", Fallback: "stream stopped", Video: video.DecoderStatus{Codec: "HEVC", Backend: "MediaCodec"}}
	h.size = image.Pt(390, 600)
	h.frame()
	tapToolbarControl(t, h, "Show toolbar")
	revealControl(t, h, "Session controls", "Show connection information", semantic.Button)
	tapToolbarControl(t, h, "Show connection information")
	if !hasSessionControl(h, "ZRLE") || hasSessionControl(h, "HEVC") || hasSessionControl(h, "MediaCodec") {
		t.Fatal("fallback retained the old video codec in the compact card")
	}
}
