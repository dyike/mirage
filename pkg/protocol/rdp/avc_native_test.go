package rdp

import (
	"image"
	"os/exec"
	"runtime"
	"testing"

	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/media/video"
)

// This exercises the real platform boundary; it is not a Windows RDP
// interoperability test. A single independent access unit can be repeated.
func avcNativeStream(t *testing.T) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	data, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=30", "-frames:v", "1", "-pix_fmt", "yuv420p", "-c:v", "libx264", "-bf", "0", "-x264-params", "aud=1", "-f", "h264", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAVCSPSWithIndependentEncoder(t *testing.T) {
	nals := video.SplitAnnexB(avcNativeStream(t))
	count := 0
	for _, nal := range nals {
		if video.NALType(video.H264, nal) != 7 {
			continue
		}
		count++
		if err := validateAVCSPS(nal, 320, 240); err != nil {
			t.Fatal(err, nal)
		}
		if validateAVCSPS(nal, 16, 16) == nil || validateAVCSPS(nal, 336, 240) == nil {
			t.Fatal("SPS dimensions not bounded")
		}
		for n := 0; n < 5; n++ {
			if validateAVCSPS(nal[:n], 320, 240) == nil {
				t.Fatal("truncated SPS accepted")
			}
		}
		if n := testing.AllocsPerRun(100, func() { _ = validateAVCSPS(nal, 320, 240) }); n != 0 {
			t.Fatal(n)
		}
	}
	if count != 1 {
		t.Fatal("expected encoder SPS", count)
	}
}

func TestAVCNativeGraphicsRetainedAfterClose(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("VideoToolbox requires Apple arm64")
	}
	stream := avcNativeStream(t)
	cpu, native := 0, 0
	var retained uintptr
	defer func() { video.ReleaseBuffer(retained) }()
	var first [4]byte
	g := newGFXEngine(Config{AVC: true, OnUpdate: func(fb *frame.Framebuffer, _ []image.Rectangle) { cpu++; copy(first[:], fb.Pix[:4]) }, OnVideoFrame: func(f video.Frame) {
		video.RetainBuffer(f.Buffer)
		video.ReleaseBuffer(retained)
		retained = f.Buffer
		native++
		if f.W != 320 || f.H != 240 || f.SurfaceSize != image.Pt(320, 240) || len(f.Pix) != 0 {
			t.Error("native frame dimensions/ownership", f.W, f.H, f.SurfaceSize)
		}
	}}, nil)
	defer g.close()
	dispatchOK(t, g, gfxCommand(0x13, gfxDwords(gfxVersion81, 4, gfxSmallCache|gfxAVC420)), gfxReset(320, 240), gfxCreate(1, 320, 240), gfxMap(1, 0, 0))
	data := avcData(image.Rect(0, 0, 320, 240))
	data = append(data[:14], stream...)
	for id := uint32(1); id <= 31; id++ {
		dispatchOK(t, g, gfxStart(id), gfxWire(1, gfxCodecAVC420, gfxFormatXRGB, image.Rect(0, 0, 320, 240), data), gfxEnd(id))
	}
	if cpu != 29 || native != 2 || retained == 0 {
		t.Fatal("native transition", cpu, native, retained)
	}
	s, _ := g.surfaces.get(1)
	status := s.avc.decoder.Status()
	if !status.HardwareKnown || !status.Hardware {
		t.Fatal("hardware decode not observed", status)
	}
	g.close()
	pixels := make([]byte, 320*240*4)
	if err := video.CopyBGRA(retained, pixels, 320*4, 320, 240); err != nil {
		t.Fatal(err)
	}
	if pixels[0] != first[2] || pixels[1] != first[1] || pixels[2] != first[0] || pixels[3] != 255 {
		t.Fatal("retained native pixels differ from composed frame", pixels[:4], first)
	}
}

func FuzzAVCSPS(f *testing.F) {
	f.Add([]byte{0x67, 0x42, 0, 0x1e, 0xf4, 0x44, 0x72})
	f.Add([]byte{0x67, 0x64, 0, 0x1e, 0xac, 0xd9})
	f.Fuzz(func(t *testing.T, data []byte) { _ = validateAVCSPS(data, 1920, 1080) })
}
