package rdp

import (
	"bytes"
	"encoding/binary"
	"image"
	"testing"

	"github.com/dyike/mirage/pkg/media/frame"
)

func fpFragment(code, frag byte, data []byte) []byte {
	b := []byte{code | frag<<4}
	b = binary.LittleEndian.AppendUint16(b, uint16(len(data)))
	return append(b, data...)
}

func TestFastOutputFragmentationAndPoison(t *testing.T) {
	var f fastOutput
	var got []byte
	calls := 0
	handle := func(code byte, data []byte) error {
		if code != 1 {
			t.Fatal(code)
		}
		got = append(got, data...)
		calls++
		return nil
	}
	for _, data := range [][]byte{fpFragment(1, 2, []byte{1, 2}), fpFragment(1, 3, []byte{3}), append(fpFragment(1, 1, []byte{4}), fpFragment(1, 0, []byte{5})...)} {
		if err := f.accept(packet{fastPath: true, payload: data}, handle); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(got, []byte{1, 2, 3, 4, 5}) || calls != 2 {
		t.Fatal(got, calls)
	}
	if f.accept(packet{fastPath: true, payload: fpFragment(1, 1, []byte{1})}, handle) == nil {
		t.Fatal("orphan LAST accepted")
	}
	if f.accept(packet{fastPath: true, payload: fpFragment(1, 0, []byte{1})}, handle) == nil {
		t.Fatal("failed reassembler reused")
	}
	for _, data := range [][]byte{{1, 2}, {0x81, 0x20, 0, 0}, append(fpFragment(1, 2, []byte{1}), fpFragment(2, 1, []byte{2})...)} {
		var f fastOutput
		if f.accept(packet{fastPath: true, payload: data}, handle) == nil {
			t.Fatal("bad fast-path accepted", data)
		}
	}
}

func TestInterleavedOrdersAndFirstRowTransition(t *testing.T) {
	for _, tt := range []struct {
		data, want []byte
		w, h       int
	}{
		{[]byte{2, 2}, []byte{0, 0, 255, 0}, 4, 1}, // consecutive background inserts foreground
		{[]byte{2, 2}, []byte{0, 0, 0, 0}, 2, 2},   // reset insertion only across first row
		{[]byte{0x84, 1, 2, 3, 4, 0x24}, []byte{1, 2, 3, 4, 254, 253, 252, 251}, 4, 2},
		{[]byte{0xd1, 0x55, 0x0f}, []byte{0x55, 0x55, 0x55, 0x55, 0, 0, 0, 0}, 8, 1},
		{[]byte{0xe2, 3, 4, 0xfd, 0xfe}, []byte{3, 4, 3, 4, 255, 0}, 6, 1},
		{[]byte{0xf9, 0xfa}, []byte{255, 255, 0, 0, 0, 0, 0, 0, 255, 0, 255, 0, 0, 0, 0, 0}, 16, 1},
		{[]byte{0xf6, 4, 0, 0x23}, []byte{0x23, 0x23, 0x23, 0x23}, 4, 1},
	} {
		got := make([]byte, len(tt.want))
		if err := decodeInterleaved(tt.data, got, tt.w, tt.h, 8); err != nil || !bytes.Equal(got, tt.want) {
			t.Fatalf("%x: %x want %x, %v", tt.data, got, tt.want, err)
		}
	}
	for _, data := range [][]byte{{0xf0, 0, 0}, {0xff}, {0x84, 1}, {0xe2, 3}, {0x25}, {0xf5, 1, 0}} {
		if decodeInterleaved(data, make([]byte, 4), 4, 1, 8) == nil {
			t.Fatal("invalid RLE accepted", data)
		}
	}
	got := make([]byte, 4)
	if err := decodeInterleaved([]byte{0xc2, 0x34, 0x12}, got, 2, 1, 16); err != nil || !bytes.Equal(got, []byte{0x34, 0x12, 0x34, 0x12}) {
		t.Fatal(got, err)
	}
}

func classicBitmap(w, h, depth, flags int, payload []byte) []byte {
	b := gfxWords(1, 0, 0, uint16(w-1), uint16(h-1), uint16(w), uint16(h), uint16(depth), uint16(flags), uint16(len(payload)))
	return append(b, payload...)
}

func TestClassicBitmapRawRLEPlanarAndPresentation(t *testing.T) {
	f := newFrameControl(2, func(frameAck, uint64) error { return nil }, nil)
	defer func() { f.stop(); <-f.done }()
	updates := 0
	g := newGFXEngine(Config{OnUpdate: func(*frame.Framebuffer, []image.Rectangle) { updates++ }}, f)
	defer g.close()
	c := newClassicOutput(g)
	if err := c.resize(2, 2); err != nil {
		t.Fatal(err)
	}
	if err := c.bitmaps(classicBitmap(2, 2, 24, 0, []byte{255, 0, 0, 0, 255, 0, 0, 0, 0, 0, 255, 255, 255, 255, 0, 0})); err != nil {
		t.Fatal(err)
	}
	want := []byte{255, 0, 0, 255, 255, 255, 255, 255, 0, 0, 255, 255, 0, 255, 0, 255}
	if !bytes.Equal(g.fb.Pix, want) {
		t.Fatal(g.fb.Pix)
	}
	if err := c.bitmaps(classicBitmap(2, 2, 16, 0x401, []byte{0x64, 0x1f, 0})); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(g.fb.Pix, bytes.Repeat([]byte{0, 0, 255, 255}, 4)) {
		t.Fatal(g.fb.Pix)
	}
	// NA raw R/G/B planes in bottom-up order, plus required pad.
	if err := c.bitmaps(classicBitmap(2, 2, 32, 0x401, []byte{0x20, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 0})); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(g.fb.Pix[:4], []byte{3, 7, 11, 255}) || updates != 3 || f.submitted.Load() != 3 {
		t.Fatal(g.fb.Pix, updates, f.stats())
	}
	if c.bitmaps(append(classicBitmap(2, 2, 24, 0, make([]byte, 16)), 1)) == nil {
		t.Fatal("trailing bitmap bytes")
	}
}

func TestPointerCacheLifetimeAndAlpha(t *testing.T) {
	var images []*image.RGBA
	p := pointerDecoder{onCursor: func(img *image.RGBA, _ image.Point) { images = append(images, img) }}
	// One opaque red pixel and one transparent pixel, bottom-up BGRA.
	b := gfxWords(0, 0, 0, 2, 1, 0, 8)
	b = append(b, 0, 0, 255, 255, 0, 255, 0, 0)
	if err := p.color(b, 32); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(images[0].Pix, []byte{255, 0, 0, 255, 0, 0, 0, 0}) {
		t.Fatal(images[0].Pix)
	}
	copy(b[14:], []byte{255, 0, 0, 255})
	if err := p.color(b, 32); err != nil {
		t.Fatal(err)
	}
	if images[0].Pix[0] != 255 || images[1].Pix[0] != 0 {
		t.Fatal("cursor overwrite mutated borrowed UI image")
	}
	if err := p.cached([]byte{0, 0}); err != nil || images[2] != images[1] {
		t.Fatal(err)
	}
	if p.cached([]byte{1, 0}) == nil || p.cached([]byte{25, 0}) == nil {
		t.Fatal("empty/out of range cursor")
	}
	if p.color(b[:len(b)-1], 32) == nil {
		t.Fatal("short cursor")
	}
	if err := p.system(0); err != nil || !images[3].Bounds().Empty() {
		t.Fatal(err)
	}
}

func FuzzInterleaved(f *testing.F) {
	f.Add([]byte{0xc2, 0x34, 0x12})
	f.Fuzz(func(t *testing.T, data []byte) {
		var buf [16 * 16 * 3]byte
		_ = decodeInterleaved(data, buf[:], 16, 16, 24)
	})
}

func FuzzFastOutput(f *testing.F) {
	f.Add(fpFragment(3, 0, nil))
	f.Fuzz(func(t *testing.T, data []byte) {
		var out fastOutput
		_ = out.accept(packet{fastPath: true, payload: data}, func(byte, []byte) error { return nil })
	})
}
