//go:build (windows || (linux && !android)) && (amd64 || arm64)

package rdp

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/media/video"
)

func TestPlatformAVCHardwareMixedGraphics(t *testing.T) {
	flag := "MIRAGE_TEST_WINDOWS_VIDEO"
	if runtime.GOOS == "linux" {
		flag = "MIRAGE_TEST_LINUX_VIDEO"
	}
	if os.Getenv(flag) != "1" {
		t.Skip("requires configured platform GPU")
	}
	if !prepareAVC(true) {
		t.Fatal("platform AVC capability was disabled")
	}
	stream, err := os.ReadFile(filepath.Join("..", "..", "media", "video", "testdata", "red.h264"))
	if err != nil {
		t.Fatal(err)
	}
	updates, native := 0, 0
	g := newGFXEngine(Config{AVC: true, OnUpdate: func(*frame.Framebuffer, []image.Rectangle) { updates++ }, OnVideoFrame: func(video.Frame) { native++ }}, nil)
	defer g.close()
	dispatchOK(t, g, gfxCommand(0x13, gfxDwords(gfxVersion81, 4, gfxSmallCache|gfxAVC420)), gfxReset(319, 241), gfxCreate(1, 319, 241), gfxMap(1, 0, 0))
	send := func(id uint32, r image.Rectangle) {
		data := avcData(r)
		data = append(data[:14], stream...)
		dispatchOK(t, g, gfxStart(id), gfxWire(1, gfxCodecAVC420, gfxFormatXRGB, image.Rect(0, 0, 319, 241), data), gfxEnd(id))
	}
	for id := uint32(1); id <= 32; id++ {
		send(id, image.Rect(0, 0, 319, 241))
	}
	if pixel := g.fb.Pix[:4]; pixel[0] < 200 || pixel[1] > 40 || pixel[2] > 40 {
		t.Fatalf("wrong RGB hardware output: %v", pixel)
	}
	dispatchOK(t, g, gfxStart(33), gfxFill(1, 0xff112233, image.Rect(1, 1, 3, 3)), gfxEnd(33))
	send(34, image.Rect(0, 0, 1, 1))
	i := (319 + 1) * 4
	if !bytes.Equal(g.fb.Pix[i:i+4], []byte{0x11, 0x22, 0x33, 255}) {
		t.Fatal("masked hardware decode damaged newer CPU pixels", g.fb.Pix[i:i+4])
	}
	s, _ := g.surfaces.get(1)
	status := s.avc.decoder.Status()
	if !status.HardwareKnown || !status.Hardware || updates < 33 || native != 0 {
		t.Fatalf("not composed through GPU decode: %+v updates=%d native=%d", status, updates, native)
	}
	client := &Client{gfx: g}
	client.publishGraphics()
	if stats := client.GraphicsStats(); stats.HardwareDecoders != 1 || stats.NativeBuffers != 0 || stats.Video.Backend == "" {
		t.Fatalf("GPU decode was mislabeled as CPU: %+v", stats)
	}
	t.Logf("RDP AVC420: %+v", status)
}
