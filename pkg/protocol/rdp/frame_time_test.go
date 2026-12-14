package rdp

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/mirage/pkg/media/frame"
)

func TestFrameSourceTimeDecodesUTCAcrossMidnight(t *testing.T) {
	for _, source := range []time.Time{
		time.Date(2026, 10, 28, 23, 59, 59, 980_000_000, time.UTC),
		time.Date(2026, 10, 29, 0, 0, 0, 10_000_000, time.UTC),
	} {
		stamp := uint32(source.Hour())<<22 | uint32(source.Minute())<<16 | uint32(source.Second())<<10 | uint32(source.Nanosecond()/1_000_000)
		if got := frameSourceTime(stamp, source.Add(50*time.Millisecond)); got != source {
			t.Fatalf("got %v, want remote frame time %v", got, source)
		}
	}
	for _, stamp := range []uint32{0, 1000, 60 << 10, 60 << 16, 24 << 22} {
		if !frameSourceTime(stamp, time.Now()).IsZero() {
			t.Fatal("invalid/unavailable timestamp became a measurement", stamp)
		}
	}
}

func TestGraphicsPreservesSourceTimeOnTheMatchingPicture(t *testing.T) {
	var shown []time.Time
	g := newGFXEngine(Config{OnUpdate: func(fb *frame.Framebuffer, _ []image.Rectangle) {
		shown = append(shown, fb.Timing.Source)
	}}, nil)
	defer g.close()
	dispatchOK(t, g, gfxConfirm(), gfxReset(1, 1), gfxCreate(1, 1, 1), gfxMap(1, 0, 0))
	source := time.Now().UTC().Add(-100 * time.Millisecond).Truncate(time.Millisecond)
	stamp := uint32(source.Hour())<<22 | uint32(source.Minute())<<16 | uint32(source.Second())<<10 | uint32(source.Nanosecond()/1_000_000)
	dispatchOK(t, g, gfxCommand(0xb, gfxDwords(stamp, 1)), gfxWire(1, gfxCodecRaw, gfxFormatXRGB, image.Rect(0, 0, 1, 1), []byte{1, 2, 3, 0}), gfxEnd(1))
	dispatchOK(t, g, gfxStart(2), gfxWire(1, gfxCodecRaw, gfxFormatXRGB, image.Rect(0, 0, 1, 1), []byte{3, 2, 1, 0}), gfxEnd(2))
	if len(shown) != 2 || !shown[0].Equal(source) || !shown[1].IsZero() {
		t.Fatal("source timestamp was lost or leaked to the next untimed frame", shown)
	}
}
