package rdp

import (
	"bytes"
	"image"
	"testing"
)

func testBitmap(w, h int) *gfxBitmap {
	b := &gfxBitmap{w: w, h: h, pix: make([]byte, w*h*4), alpha: true}
	for i := range b.pix {
		b.pix[i] = byte(i * 7)
	}
	return b
}

func TestBitmapFillRawAndFormats(t *testing.T) {
	b := testBitmap(4, 3)
	r := image.Rect(1, 1, 3, 3)
	if err := b.fill(r, 0x12345678); err != nil {
		t.Fatal(err)
	}
	if got := b.pix[(1*4+1)*4:][:4]; !bytes.Equal(got, []byte{0x78, 0x56, 0x34, 0x12}) {
		t.Fatalf("ARGB fill %x", got)
	}
	b.alpha = false
	if err := b.fill(r, 0x12345678); err != nil {
		t.Fatal(err)
	}
	if got := b.pix[(1*4+1)*4:][:4]; !bytes.Equal(got, []byte{0x78, 0x56, 0x34, 0xff}) {
		t.Fatalf("XRGB fill %x", got)
	}
	b.alpha = true
	data := bytes.Repeat([]byte{1, 2, 3, 4}, 4)
	if err := b.raw(r, data, gfxFormatXRGB); err != nil {
		t.Fatal(err)
	}
	if b.pix[(1*4+1)*4+3] != 255 {
		t.Fatal("XRGB raw retained undefined alpha")
	}
	if err := b.raw(r, data, gfxFormatARGB); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b.pix[(1*4+1)*4:][:8], data[:8]) {
		t.Fatal("ARGB raw did not preserve alpha")
	}
	for _, bad := range []image.Rectangle{image.Rect(-1, 0, 1, 1), image.Rect(0, 0, 5, 1), {}, image.Rect(0, 0, 1, 4)} {
		if err := b.fill(bad, 0); err == nil {
			t.Fatal("accepted invalid fill rectangle")
		}
	}
	if b.raw(r, data[:len(data)-1], gfxFormatARGB) == nil || b.raw(r, data, 0x22) == nil {
		t.Fatal("accepted invalid raw size/format")
	}
}

func TestBitmapOverlappingCopies(t *testing.T) {
	for _, at := range []image.Point{{0, 0}, {1, 0}, {0, 1}, {1, 1}, {2, 2}} {
		b := testBitmap(5, 5)
		before := bytes.Clone(b.pix)
		want := bytes.Clone(before)
		r := image.Rect(1, 1, 4, 4)
		for y := 0; y < 3; y++ {
			copy(want[((at.Y+y)*5+at.X)*4:][:12], before[((1+y)*5+1)*4:][:12])
		}
		if err := b.copyFrom(b, r, at); err != nil || !bytes.Equal(b.pix, want) {
			t.Fatalf("overlap at %v: %v", at, err)
		}
	}
	src, dst := testBitmap(1, 1), testBitmap(1, 1)
	src.alpha = false
	if err := dst.copyFrom(src, src.bounds(), image.Point{}); err != nil || dst.pix[3] != 255 {
		t.Fatal("XRGB source leaked undefined alpha into ARGB")
	}
	if err := dst.copyFrom(nil, image.Rect(0, 0, 1, 1), image.Point{}); err == nil {
		t.Fatal("nil source accepted")
	}
}

func TestSurfaceMemoryBudgetAndLifecycle(t *testing.T) {
	s := surfaceStore{limit: 48}
	a, err := s.create(1, 2, 3, gfxFormatXRGB)
	if err != nil || s.used != 24 {
		t.Fatalf("create %+v %v", a, err)
	}
	for i := 3; i < len(a.pix); i += 4 {
		if a.pix[i] != 255 {
			t.Fatal("new XRGB surface has undefined alpha")
		}
	}
	if _, err := s.create(2, 2, 3, gfxFormatARGB); err != nil {
		t.Fatal(err)
	}
	if _, err := s.create(3, 1, 1, gfxFormatXRGB); err == nil || s.used != 48 {
		t.Fatal("surface budget exceeded")
	}
	if _, err := s.create(1, 1, 1, gfxFormatXRGB); err == nil {
		t.Fatal("duplicate surface accepted")
	}
	if err := s.remove(1); err != nil || s.used != 24 || len(a.pix) != 0 {
		t.Fatal("deleted surface retained pixels or quota")
	}
	if err := s.remove(1); err == nil {
		t.Fatal("missing surface deletion ignored")
	}
	if _, err := s.create(3, 1, 1, gfxFormatXRGB); err != nil {
		t.Fatal("freed surface budget not reusable")
	}
	s.clear()
	if s.used != 0 || len(s.items) != 0 {
		t.Fatal("surface lifecycle did not release resources")
	}
	for _, size := range []image.Point{{0, 1}, {1, -1}, {65536, 1}, {65535, 65535}} {
		if _, err := s.create(1, size.X, size.Y, gfxFormatXRGB); err == nil {
			t.Fatalf("invalid/over-budget size %v accepted", size)
		}
	}
}

func BenchmarkSolidFill(b *testing.B) {
	surface := testBitmap(1920, 1080)
	r := surface.bounds()
	b.SetBytes(int64(len(surface.pix)))
	b.ReportAllocs()
	for b.Loop() {
		if err := surface.fill(r, 0xff123456); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSurfaceCopy(b *testing.B) {
	src, dst := testBitmap(1920, 1080), testBitmap(1920, 1080)
	r := src.bounds()
	b.SetBytes(int64(len(src.pix)))
	b.ReportAllocs()
	for b.Loop() {
		if err := dst.copyFrom(src, r, image.Point{}); err != nil {
			b.Fatal(err)
		}
	}
}
