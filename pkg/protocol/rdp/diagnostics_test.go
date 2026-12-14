package rdp

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dyike/mirage/pkg/protocol/rdp/nla"
)

func TestHandshakeTimeoutReportsWaitingStage(t *testing.T) {
	for _, stage := range []string{"mcs-connect-response", "licensing", "demand-active"} {
		t.Run(stage, func(t *testing.T) {
			tr := scriptedTransport(t, func(conn *tls.Conn) error {
				reader := &packetReader{r: conn}
				if _, err := reader.next(); err != nil {
					return err
				}
				if stage == "demand-active" {
					if err := peerWriteData(conn, 1003, unhex("80000000ff031000070000000200000004000000")); err != nil {
						return err
					}
				}
				_, err := io.Copy(io.Discard, conn)
				if errors.Is(err, net.ErrClosed) {
					return nil
				}
				return err
			})
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			var err error
			if stage == "mcs-connect-response" {
				_, err = tr.connectMCS(ctx, Config{})
			} else {
				_, err = tr.activate(ctx, Config{}, mcsChannels{user: 1007, io: 1003, drdynvc: 1004})
			}
			var handshake *HandshakeError
			if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &handshake) || handshake.Stage != stage || handshake.Elapsed <= 0 {
				t.Fatalf("waiting %s: %v", stage, err)
			}
		})
	}
}

func TestConnectionDiagnosticsRedactPeerAndCredentials(t *testing.T) {
	var out bytes.Buffer
	old := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(old)
	p := newConnectionProgress(Config{ConnectionDiagnostics: true, Username: "private-account", Password: "private-password"}, "credssp")
	reason := errors.New("private-account private-password peer reason")
	err := p.finish(&AuthError{reason})
	var auth *AuthError
	if !errors.As(err, &auth) || !errors.Is(err, reason) {
		t.Fatal("diagnostic wrapper lost error chain")
	}
	line := out.String()
	if !strings.Contains(line, "error=authentication_rejected") || !strings.Contains(line, "protocol=rdp") {
		t.Fatal(line)
	}
	if strings.Contains(line, "private-") || strings.Contains(line, "peer reason") {
		t.Fatal("diagnostic log disclosed private data", line)
	}
}

// A decoder failure is this client's own fixed text and is logged as such.
func TestConnectionDiagnosticsLogOwnErrors(t *testing.T) {
	var out bytes.Buffer
	old := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(old)
	p := newConnectionProgress(Config{ConnectionDiagnostics: true}, "run")
	p.finish(fmt.Errorf("decode surface: %w", errors.New("video: decode: -12909")))
	if !strings.Contains(out.String(), `"video: decode: -12909"`) || strings.Contains(out.String(), "decode surface") {
		t.Fatal(out.String())
	}
}

func TestConnectionDiagnosticsPreserveAuthenticationStepAndReset(t *testing.T) {
	p := newConnectionProgress(Config{}, "credssp")
	cause := &net.OpError{Op: "read", Err: syscall.ECONNRESET}
	err := p.finish(&nla.HandshakeError{Stage: "receive-public-key", Err: cause})
	var handshake *HandshakeError
	if !errors.As(err, &handshake) || handshake.Stage != "credssp.receive-public-key" || !errors.Is(err, syscall.ECONNRESET) || connectionErrorClass(err) != "connection_reset" {
		t.Fatal("lost authentication stage or network cause", err)
	}
}

func TestHandshakeCancellationKeepsAuthenticationStep(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, cause := range []error{context.Canceled, syscall.ECONNRESET} {
		original := &nla.HandshakeError{Stage: "receive-challenge", Err: cause}
		err := handshakeError(ctx, original)
		var step *nla.HandshakeError
		if !errors.Is(err, context.Canceled) || !errors.As(err, &step) || step != original {
			t.Fatal("cancellation discarded authentication step", err)
		}
	}
}

func TestGraphicsDiagnosticsNativeAccountingAndCleanup(t *testing.T) {
	g, b := fakeAVCEngine(t, 4, 4, 16, 16)
	for id := uint32(1); id <= 31; id++ {
		avcFrame(t, g, id, image.Rect(0, 0, 4, 4))
	}
	c := &Client{gfx: g}
	c.publishGraphics()
	stats := c.GraphicsStats()
	if stats.Decoders != 1 || stats.HardwareDecoders != 1 || stats.NativeBuffers != 1 || stats.NativeBufferBytes != 16*16*4 || stats.SurfaceBytes != 4*4*4 || stats.CacheCapacity != 16<<20 || stats.Encoding != "H.264" {
		t.Fatal(stats)
	}
	if n := testing.AllocsPerRun(100, func() { c.publishGraphics() }); n != 0 {
		t.Fatal(n)
	}
	c.cleanupOwned()
	stats = c.GraphicsStats()
	if stats.SurfaceBytes != 0 || stats.ProgressiveBytes != 0 || stats.CacheCapacity != 0 || stats.NativeBuffers != 0 || b.outstanding() != 0 {
		t.Fatal(stats, b.outstanding())
	}
}

func TestGraphicsEncodingReportsLastSuccessfulCodec(t *testing.T) {
	g := newGFXEngine(Config{}, nil)
	defer g.close()
	dispatchOK(t, g, gfxConfirm(), gfxReset(1, 1), gfxCreate(1, 1, 1), gfxMap(1, 0, 0))
	c := &Client{gfx: g}
	c.publishGraphics()
	if c.GraphicsStats().Encoding != "" {
		t.Fatal("negotiation claimed an encoding before receiving pixels")
	}
	dispatchOK(t, g, gfxStart(1), gfxWire(1, gfxCodecRaw, gfxFormatXRGB, image.Rect(0, 0, 1, 1), []byte{1, 2, 3, 0}), gfxEnd(1))
	c.publishGraphics()
	if c.GraphicsStats().Encoding != "Raw" {
		t.Fatal(c.GraphicsStats())
	}
	if err := g.dispatch(gfxBlock(gfxStart(2), gfxWire(1, gfxCodecPlanar, gfxFormatXRGB, image.Rect(0, 0, 1, 1), nil))); err == nil {
		t.Fatal("accepted a truncated planar frame")
	}
	c.publishGraphics()
	if c.GraphicsStats().Encoding != "Raw" {
		t.Fatal("failed decode replaced the last successful encoding")
	}
}

func TestFastPathPublishesClassicBitmapEncoding(t *testing.T) {
	g := newGFXEngine(Config{}, nil)
	defer g.close()
	c := &Client{gfx: g, classic: newClassicOutput(g)}
	if err := c.classic.resize(2, 2); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		bitmap []byte
	}{
		{"Raw", classicBitmap(2, 2, 24, 0, make([]byte, 16))},
		{"Interleaved RLE", classicBitmap(2, 2, 16, 0x401, []byte{0x64, 0x1f, 0})},
		{"Planar", classicBitmap(2, 2, 32, 0x401, []byte{0x20, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 0})},
	} {
		// Incomplete Fast-path fragments must leave the last observed codec
		// intact; completing the bitmap must publish without another channel PDU.
		before := c.GraphicsStats().Encoding
		payload := append(gfxWords(1), tc.bitmap...)
		split := len(payload) / 2
		if err := c.fastPathData(packet{fastPath: true, payload: fpFragment(1, 2, payload[:split])}); err != nil {
			t.Fatal(err)
		}
		if got := c.GraphicsStats().Encoding; got != before {
			t.Fatalf("incomplete bitmap changed encoding from %q to %q", before, got)
		}
		if err := c.fastPathData(packet{fastPath: true, payload: fpFragment(1, 1, payload[split:])}); err != nil {
			t.Fatal(err)
		}
		if got := c.GraphicsStats().Encoding; got != tc.name {
			t.Fatalf("bitmap encoding = %q, want %q", got, tc.name)
		}
	}
	bad := append(gfxWords(1), classicBitmap(2, 2, 24, 0, []byte{1})...)
	if err := c.fastPathData(packet{fastPath: true, payload: fpFragment(1, 0, bad)}); err == nil {
		t.Fatal("accepted a truncated raw bitmap")
	}
	if got := c.GraphicsStats().Encoding; got != "Planar" {
		t.Fatalf("failed decoding replaced the observed codec: %q", got)
	}
}
