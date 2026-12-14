package rdp

import (
	"bytes"
	"encoding/binary"
	"image"
	"testing"
)

func clearMessage(flags, seq byte, residual, bands, sub []byte) []byte {
	b := []byte{flags, seq}
	b = append(b, gfxDwords(uint32(len(residual)), uint32(len(bands)), uint32(len(sub)))...)
	b = append(b, residual...)
	b = append(b, bands...)
	return append(b, sub...)
}

func TestClearResidualGlyphAndSequence(t *testing.T) {
	d := clearDecoder{}
	b := testBitmap(4, 4)
	payload := clearMessage(1, 0, []byte{1, 2, 3, 16}, nil, nil)
	payload = append(append([]byte{1, 0}, gfxWords(3999)...), payload[2:]...)
	if err := d.decode(b, b.bounds(), payload); err != nil || !bytes.Equal(b.pix, bytes.Repeat([]byte{1, 2, 3, 255}, 16)) {
		t.Fatal("residual", err, b.pix)
	}
	for _, seq := range []byte{1, 2} {
		if err := d.decode(b, b.bounds(), append([]byte{3, seq}, gfxWords(3999)...)); err != nil {
			t.Fatal("glyph hit", err)
		}
	}
	if err := d.decode(b, image.Rect(0, 0, 2, 2), append([]byte{3, 3}, gfxWords(3999)...)); err == nil {
		t.Fatal("wrong glyph area")
	}
	d.seq = 255
	payload = clearMessage(0, 255, []byte{7, 8, 9, 16}, nil, nil)
	if err := d.decode(b, b.bounds(), payload); err != nil || d.seq != 0 {
		t.Fatal("sequence wrap", err, d.seq)
	}
	payload[1] = 0
	if err := d.decode(b, b.bounds(), payload); err != nil || d.seq != 1 {
		t.Fatal(err)
	}
	if err := d.decode(b, b.bounds(), payload); err == nil {
		t.Fatal("stale sequence accepted")
	}
}

func TestClearBandsShortAndFullCacheHits(t *testing.T) {
	d := clearDecoder{}
	b := testBitmap(3, 4)
	band := append(gfxWords(0, 2, 0, 3), 9, 8, 7)
	band = append(band, 1, 3, 1, 2, 3, 4, 5, 6) // short miss: rows [1,3)
	band = append(band, 0, 0x40, 1)             // short hit at the same vertical offset
	band = append(band, 0, 0x80)                // full V-bar hit; does not advance cursor
	payload := clearMessage(0, 0, nil, band, nil)
	if err := d.decode(b, b.bounds(), payload); err != nil {
		t.Fatal(err)
	}
	for y, want := range [][]byte{{9, 8, 7, 255}, {1, 2, 3, 255}, {4, 5, 6, 255}, {9, 8, 7, 255}} {
		for x := range 3 {
			at := (y*3 + x) * 4
			if !bytes.Equal(b.pix[at:at+4], want) {
				t.Fatal("band pixels", b.pix)
			}
		}
	}
	if d.barAt != 2 || d.shortAt != 1 {
		t.Fatal("cursor counts", d.barAt, d.shortAt)
	}
	// CACHE_RESET resets cursors but cached columns remain valid.
	payload = clearMessage(4, 1, nil, append(append(gfxWords(0, 0, 0, 3), 9, 8, 7), 1, 0x80), nil)
	if err := d.decode(b, b.bounds(), payload); err != nil || d.barAt != 0 || d.shortAt != 0 {
		t.Fatal("reset retained columns", err)
	}
	d.barAt, d.shortAt = 32767, 16383
	payload = clearMessage(0, 2, nil, append(append(gfxWords(0, 0, 0, 3), 9, 8, 7), 1, 1), nil) // empty short bar
	if err := d.decode(b, b.bounds(), payload); err != nil || d.barAt != 0 || d.shortAt != 0 {
		t.Fatal("cursor wrap", err)
	}
}

func TestClearSubcodecsAndNormativeRLEX(t *testing.T) {
	d := clearDecoder{seq: 13}
	b := testBitmap(78, 17)
	// MS-RDPEGFX 4.1.2: a complete RLEX subcodec with 14 colors and
	// sequences that cross scanline boundaries.
	data := unhex("000d000000000000000082000000000000004e00110075000000020effffff000000dbffff003a90ffb66666b6ffb6660090dbff00003adb903a3a90db660000ffffb66464641104114c114c114c114c114c0047130001010400010000471600110200472900110100490a00010004000100004a0a00090001000047050001011c000100114c114c114c00470d4d004d")
	if err := d.decode(b, b.bounds(), data); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b.pix[:24], []byte{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 0, 0, 0, 255}) {
		t.Fatal("normative RLEX prefix")
	}
	if !bytes.Equal(b.pix[len(b.pix)-4:], []byte{255, 255, 255, 255}) {
		t.Fatal("normative RLEX final pixel")
	}
	// Raw and NSCodec subrectangles overwrite residual pixels at offsets.
	small := testBitmap(4, 4)
	sub := append(gfxWords(1, 1, 1, 1), gfxDwords(3)...)
	sub = append(sub, 0, 7, 8, 9)
	// NSCodec's 20-byte header requires enough area for the subcodec's
	// normative bitmapDataByteCount <= 3*w*h constraint: use 4x4 instead.
	// Compress planes so the entire NSCodec stream is within 48 bytes.
	nsc := append(gfxDwords(7, 7, 7, 0), 1, 0, 0, 0)
	nsc = append(nsc, 100, 100, 10, 100, 100, 100, 100, 0, 0, 10, 0, 0, 0, 0, 0, 0, 10, 0, 0, 0, 0)
	subNSC := append(append(gfxWords(0, 0, 4, 4), gfxDwords(uint32(len(nsc)))...), 1)
	subNSC = append(subNSC, nsc...)
	d = clearDecoder{}
	if err := d.decode(small, small.bounds(), clearMessage(0, 0, nil, nil, append(subNSC, sub...))); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(small.pix[:4], []byte{100, 100, 100, 255}) || !bytes.Equal(small.pix[(1*4+1)*4:][:4], []byte{7, 8, 9, 255}) {
		t.Fatal("layered subcodecs")
	}
}

func TestClearMalformedAndCachedDimensions(t *testing.T) {
	for _, data := range [][]byte{
		nil, {2, 0}, {1, 0, 0xa0, 0x0f}, {3, 0, 0, 0}, clearMessage(0, 1, nil, nil, nil), clearMessage(0, 0, []byte{1, 2, 3, 0}, nil, nil), clearMessage(0, 0, []byte{1, 2, 3, 5}, nil, nil),
		clearMessage(0, 0, nil, append(append(gfxWords(0, 0, 0, 1), 0, 0, 0), 0, 0x80), nil),
		clearMessage(0, 0, nil, nil, append(append(gfxWords(0, 0, 1, 1), gfxDwords(3)...), 3, 1, 2, 3)),
		clearMessage(0, 0, nil, nil, append(append(gfxWords(0, 0, 1, 1), gfxDwords(1)...), 2, 0)),
	} {
		d := clearDecoder{}
		b := testBitmap(2, 2)
		before := bytes.Clone(b.pix)
		if d.decode(b, b.bounds(), data) == nil || !bytes.Equal(b.pix, before) {
			t.Fatalf("bad clear payload %x", data)
		}
	}
	b := testBitmap(1, 1)
	if clearRLEX(b, b.bounds(), []byte{1, 1, 2, 3, 0, 0}) != nil || !bytes.Equal(b.pix, []byte{1, 2, 3, 255}) {
		t.Fatal("single-color palette")
	}
	for _, data := range [][]byte{{0}, {128}, {1, 1, 2, 3, 1, 0}, {2, 1, 2, 3, 4, 5, 6, 0x80, 0}, {1, 1, 2, 3, 0, 2}} {
		if clearRLEX(b, b.bounds(), data) == nil {
			t.Fatal("invalid palette segment", data)
		}
	}
}

func TestClearSteadyStateAllocs(t *testing.T) {
	d := clearDecoder{}
	b := testBitmap(8, 8)
	data := clearMessage(0, 0, []byte{1, 2, 3, 64}, nil, nil)
	if n := testing.AllocsPerRun(100, func() {
		data[1] = d.seq
		if d.decode(b, b.bounds(), data) != nil {
			panic("clear")
		}
	}); n != 0 {
		t.Fatal("ClearCodec allocations", n)
	}
}

func BenchmarkClearResidual(b *testing.B) {
	d := clearDecoder{}
	dst := testBitmap(1920, 1080)
	run := append([]byte{1, 2, 3, 255, 255, 255}, gfxDwords(1920*1080)...)
	data := clearMessage(0, 0, run, nil, nil)
	if err := d.decode(dst, dst.bounds(), data); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(dst.pix)))
	b.ReportAllocs()
	for b.Loop() {
		data[1] = d.seq
		if err := d.decode(dst, dst.bounds(), data); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzClear(f *testing.F) {
	f.Add(clearMessage(0, 0, []byte{1, 2, 3, 16}, nil, nil))
	f.Add(clearMessage(0, 0, nil, nil, nil))
	f.Fuzz(func(t *testing.T, data []byte) {
		// Exercise untrusted layer/segment parsing with small fixed images.
		// State/cache sequences have deterministic tests above; skip cache
		// allocations here so malformed-input coverage stays inexpensive.
		if len(data) > 0 && data[0]&1 != 0 {
			return
		}
		if len(data) >= 10 && binary.LittleEndian.Uint32(data[6:]) != 0 {
			return
		}
		d := clearDecoder{}
		dst := testBitmap(4, 4)
		before := bytes.Clone(dst.pix)
		if d.decode(dst, dst.bounds(), data) != nil && !bytes.Equal(before, dst.pix) {
			t.Fatal("malformed ClearCodec wrote pixels")
		}
	})
}
