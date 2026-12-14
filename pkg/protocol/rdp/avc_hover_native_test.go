//go:build darwin && arm64

package rdp

import (
	_ "embed"
	"image"
	"testing"

	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/media/video"
)

//go:embed testdata/hover-mask.h264
var hoverMaskStream []byte

// The second decoded picture deliberately has green columns everywhere
// outside the tooltip. RDP permits this: only its region mask is displayed.
func TestAVCNativeHoverMaskDoesNotExposeGreenColumns(t *testing.T) {
	var units [][]byte
	for _, nal := range video.SplitAnnexB(hoverMaskStream) {
		if video.NALType(video.H264, nal) == 9 || len(units) == 0 {
			units = append(units, nil)
		}
		units[len(units)-1] = append(units[len(units)-1], 0, 0, 0, 1)
		units[len(units)-1] = append(units[len(units)-1], nal...)
	}
	if len(units) != 2 {
		t.Fatal("expected two synthetic pictures")
	}
	const w, h = 320, 240
	cpu, native := 0, 0
	g := newGFXEngine(Config{AVC: true,
		OnUpdate:     func(*frame.Framebuffer, []image.Rectangle) { cpu++ },
		OnVideoFrame: func(video.Frame) { native++ },
	}, nil)
	defer g.close()
	dispatchOK(t, g, gfxCommand(0x13, gfxDwords(gfxVersion81, 4, gfxSmallCache|gfxAVC420)), gfxReset(w, h), gfxCreate(1, w, h), gfxMap(1, 0, 0))
	full, hover := image.Rect(0, 0, w, h), image.Rect(96, 80, 224, 144)
	send := func(id uint32, unit []byte, mask image.Rectangle) {
		t.Helper()
		data := append(avcData(mask)[:14], unit...)
		dispatchOK(t, g, gfxStart(id), gfxWire(1, gfxCodecAVC420, gfxFormatXRGB, full, data), gfxEnd(id))
	}
	for id := uint32(1); id <= 31; id++ {
		send(id, units[0], full)
	}
	if native != 2 || cpu != 29 {
		t.Fatalf("did not reach native output: native=%d CPU=%d", native, cpu)
	}
	baseline := video.Snapshot(g.outputVideo.Buffer)
	if baseline == nil {
		t.Fatal("no native desktop baseline")
	}
	send(32, units[1], hover)
	if native != 2 || cpu != 30 {
		t.Fatalf("hover submitted unmasked native pixels: native=%d CPU=%d", native, cpu)
	}
	s, _ := g.surfaces.get(1)
	decoded := video.Snapshot(s.avc.frame().Buffer)
	if decoded == nil || decoded.RGBAAt(0, 0).G < 180 {
		t.Fatal("test picture did not contain invalid green columns")
	}
	for y := range h {
		for x := range w {
			want := baseline.RGBAAt(x, y)
			if image.Pt(x, y).In(hover) {
				want = decoded.RGBAAt(x, y)
			}
			at := (y*w + x) * 4
			got := g.fb.Pix[at:][:4]
			if got[0] != want.R || got[1] != want.G || got[2] != want.B || got[3] != 255 {
				t.Fatalf("hover changed pixel (%d,%d): %v want %v", x, y, got, want)
			}
		}
	}
}
