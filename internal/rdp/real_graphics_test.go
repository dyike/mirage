package rdp

import (
	"context"
	"image"
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dyike/mirage/internal/frame"
	"github.com/dyike/mirage/internal/video"
)

// Opt-in protocol/native-decoder acceptance. It deliberately does not
// measure a UI renderer or assert end-to-end latency, frame rate or GC CPU.
// Play video on the test desktop so the server can choose AVC420.
func TestRealServerGraphics(t *testing.T) {
	if os.Getenv("MIRAGE_RDP_TEST_GFX") != "1" {
		t.Skip("set MIRAGE_RDP_TEST_GFX=1 for an authorized Windows test desktop")
	}
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("native AVC acceptance requires Apple arm64")
	}
	host, pin := os.Getenv("MIRAGE_RDP_TEST_HOST"), os.Getenv("MIRAGE_RDP_TEST_CERT")
	if host == "" || pin == "" {
		t.Fatal("MIRAGE_RDP_TEST_HOST and MIRAGE_RDP_TEST_CERT are required")
	}
	var cpu, native atomic.Uint64
	cfg := Config{Username: os.Getenv("MIRAGE_RDP_TEST_USER"), Domain: os.Getenv("MIRAGE_RDP_TEST_DOMAIN"), Password: os.Getenv("MIRAGE_RDP_TEST_PASS"), CertFingerprint: pin, AVC: true, DesktopSize: image.Pt(1920, 1080), ConnectionDiagnostics: true,
		OnUpdate: func(*frame.Framebuffer, []image.Rectangle) { cpu.Add(1) }, OnVideoFrame: func(video.Frame) { native.Add(1) }}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := Dial(ctx, host, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	defer func() {
		c.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("Run did not stop")
		}
	}()
	for {
		select {
		case err := <-done:
			done <- err
			t.Fatal("graphics session disconnected", err)
		case <-timer.C:
			t.Fatalf("no GFX 8.1 AVC420 within 30s; run video on the Windows desktop; graphics=%+v CPU=%d native=%d", c.GraphicsStats(), cpu.Load(), native.Load())
		case <-ticker.C:
			// Test sink consumes completed submissions; this is not a GPU
			// presentation fence and cannot establish UI performance.
			c.FramesPresented(c.SubmittedFrames())
			g := c.GraphicsStats()
			if g.Version == gfxVersion81 && g.CodecMask&(1<<gfxCodecAVC420) != 0 && g.HardwareDecoders > 0 && cpu.Load()+native.Load() >= 10 {
				t.Logf("Windows protocol/native acceptance: graphics=%+v frames=%+v CPU callbacks=%d native callbacks=%d", g, c.FrameStats(), cpu.Load(), native.Load())
				return
			}
		}
	}
}
