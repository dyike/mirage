//go:build android && cgo

package video

import (
	_ "embed"
	"testing"
	"time"

	"github.com/dyike/mirage/internal/video/internal/devicetest"
)

// Small ffmpeg-generated 8-bit, no-B-frame Annex B streams. Embedding lets
// this test binary run directly over adb without ffmpeg or fixture files.
//
//go:embed testdata/red.hevc
var androidRedHEVC []byte

//go:embed testdata/red.h264
var androidRedH264 []byte

//go:embed testdata/blue.hevc
var androidBlueHEVC []byte

func TestMediaCodecDevice(t *testing.T) {
	if !devicetest.StartBinderPool() {
		t.Fatal("standalone test requires Binder thread pool initialization; run in an APK on older Android")
	}
	for _, codec := range []Codec{HEVC, H264} {
		t.Run(codec.String(), func(t *testing.T) {
			type sample struct {
				w, h  int
				pixel [4]byte
			}
			frames := make(chan sample, 16)
			d, err := NewDecoder(codec, func(f Frame) {
				offset := (f.H/2)*f.Stride + (f.W/2)*4
				frames <- sample{f.W, f.H, [4]byte(f.Pix[offset : offset+4])}
			})
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			d.SetCPUFrames(false) // renderer callback still requires Android pixels
			check := func(stream []byte, w, h int, red bool) {
				t.Helper()
				units := accessUnits(codec, SplitAnnexB(stream))
				for _, au := range units {
					if err := d.Decode(au); err != nil {
						t.Fatal(err)
					}
				}
				deadline := time.After(5 * time.Second)
				for range len(units) {
					select {
					case frame := <-frames:
						if frame.w != w || frame.h != h {
							t.Fatalf("frame size %dx%d; want %dx%d", frame.w, frame.h, w, h)
						}
						p := frame.pixel
						if p[3] != 255 || p[1] > 25 || red && (p[2] < 230 || p[0] > 25) || !red && (p[0] < 230 || p[2] > 25) {
							t.Fatalf("wrong BGRA color %v (red=%v)", p, red)
						}
					case <-deadline:
						t.Fatalf("last frame was not delivered without another input: %+v", d.Status())
					}
				}
				status := d.Status()
				t.Logf("decoder: %+v", status)
				if status.Backend != "MediaCodec" || status.Name == "" || status.Error != "" {
					t.Fatalf("invalid status: %+v", status)
				}
				if status.HardwareKnown && !status.Hardware {
					t.Fatalf("software decoder selected: %+v", status)
				}
			}
			stream := androidRedHEVC
			if codec == H264 {
				stream = androidRedH264
			}
			check(stream, 320, 242, true)
			if codec == HEVC {
				check(androidBlueHEVC, 640, 360, false)
			}
			d.Close()
		})
	}
}
