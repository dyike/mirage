package rdp

import (
	"bytes"
	"encoding/binary"
	"image"
	"testing"
)

func rfxBlock(typ uint16, body []byte) []byte {
	b := gfxWords(typ)
	b = append(b, gfxDwords(uint32(len(body)+6))...)
	return append(b, body...)
}
func rfxHeaders(w, h uint16) []byte {
	sync := rfxBlock(0xccc0, append(gfxDwords(0xcaccacca), gfxWords(0x100)...))
	versions := rfxBlock(0xccc1, []byte{1, 1, 0, 1})
	channels := rfxBlock(0xccc2, append([]byte{1, 0}, gfxWords(w, h)...))
	context := rfxBlock(0xccc3, append([]byte{1, 255, 0}, gfxWords(64, 0x2828)...))
	return gfxBlock(sync, versions, channels, context)
}
func rfxFrame(tiles []byte, clips ...image.Rectangle) []byte {
	begin := rfxBlock(0xccc4, append([]byte{1, 0}, append(gfxDwords(0), gfxWords(1)...)...))
	region := append([]byte{1, 0, 1}, gfxWords(uint16(len(clips)))...)
	for _, r := range clips {
		region = append(region, gfxWords(uint16(r.Min.X), uint16(r.Min.Y), uint16(r.Dx()), uint16(r.Dy()))...)
	}
	region = append(region, gfxWords(0xcac1, 1)...)
	end := rfxBlock(0xccc5, []byte{1, 0})
	return gfxBlock(begin, rfxBlock(0xccc6, region), tiles, end)
}

func TestRemoteFXStreamAndClips(t *testing.T) {
	for _, clips := range [][]image.Rectangle{nil, {image.Rect(1, 2, 10, 11), image.Rect(8, 8, 60, 60)}} {
		d := rfxDecoder{}
		dst := testBitmap(66, 67)
		before := bytes.Clone(dst.pix)
		r := image.Rect(1, 2, 65, 66)
		if err := d.decode(*dst, r, gfxBlock(rfxHeaders(64, 64), rfxFrame(normativeRFX, clips...))); err != nil {
			d.close()
			t.Fatal(err)
		}
		for y := range dst.h {
			for x := range dst.w {
				inside := image.Pt(x, y).In(r)
				p := image.Pt(x, y).Sub(r.Min)
				if inside && len(clips) > 0 {
					inside = false
					for _, c := range clips {
						inside = inside || p.In(c)
					}
				}
				for c := range 4 {
					at := (y*dst.w+x)*4 + c
					if !inside {
						if dst.pix[at] != before[at] {
							t.Fatal("RemoteFX wrote outside clipping region")
						}
						continue
					}
					want := normativeRFXPixels[(p.Y*64+p.X)*4+c]
					if delta := int(dst.pix[at]) - int(want); delta < -1 || delta > 1 {
						t.Fatalf("pixel %d,%d channel %d", x, y, c)
					}
				}
			}
		}
		// Headers persist in video mode; only frame packets are needed next.
		data := rfxFrame(normativeRFX, clips...)
		if n := testing.AllocsPerRun(100, func() {
			if d.decode(*dst, r, data) != nil {
				panic("rfx")
			}
		}); n != 0 {
			d.close()
			t.Fatal("RemoteFX steady state allocations", n)
		}
		d.close()
		d.close()
	}
}

func tiledRFX(cols, rows int) []byte {
	tile := normativeRFX[27:]
	count := cols * rows
	b := append([]byte{1, 0}, gfxWords(0xcac2, 0, 0x5051)...)
	b = append(b, 1, 64)
	b = append(b, gfxWords(uint16(count))...)
	b = append(b, gfxDwords(uint32(len(tile)*count))...)
	b = append(b, normativeRFX[22:27]...)
	for y := range rows {
		for x := range cols {
			at := len(b)
			b = append(b, tile...)
			binary.LittleEndian.PutUint16(b[at+9:], uint16(x))
			binary.LittleEndian.PutUint16(b[at+11:], uint16(y))
		}
	}
	return rfxBlock(0xccc7, b)
}

func TestRemoteFXParallelTilesAndDuplicateRejection(t *testing.T) {
	d := rfxDecoder{}
	defer d.close()
	dst := testBitmap(128, 128)
	data := gfxBlock(rfxHeaders(128, 128), rfxFrame(tiledRFX(2, 2)))
	if err := d.decode(*dst, dst.bounds(), data); err != nil {
		t.Fatal(err)
	}
	for y := range 128 {
		for x := range 128 {
			i := (y*128 + x) * 4
			source := ((y%64)*128 + x%64) * 4
			if !bytes.Equal(dst.pix[i:i+4], dst.pix[source:source+4]) {
				t.Fatal("parallel tiles differ")
			}
		}
	}
	bad := tiledRFX(2, 1)
	second := 27 + len(normativeRFX) - 27
	binary.LittleEndian.PutUint16(bad[second+9:], 0) // duplicate tile (0,0)
	badStream := gfxBlock(rfxHeaders(128, 128), rfxFrame(bad))
	if d.decode(*dst, dst.bounds(), badStream) == nil {
		t.Fatal("duplicate parallel tile accepted")
	}
}

func TestRemoteFXMalformedAndGFXIntegration(t *testing.T) {
	for _, data := range [][]byte{nil, {0xc0, 0xcc, 5, 0, 0, 0}, rfxFrame(normativeRFX), gfxBlock(rfxHeaders(64, 64), rfxFrame(normativeRFX[:len(normativeRFX)-1])), gfxBlock(rfxHeaders(64, 64), rfxFrame(normativeRFX, image.Rect(0, 0, 65, 65)))} {
		d := rfxDecoder{}
		dst := testBitmap(64, 64)
		// An empty stream carries no bitmap; reject it as an invalid image.
		if d.decode(*dst, dst.bounds(), data) == nil {
			d.close()
			t.Fatal("accepted malformed RemoteFX")
		}
		d.close()
	}
	g := newGFXEngine(Config{}, nil)
	defer g.close()
	dispatchOK(t, g, gfxConfirm(), gfxReset(64, 64), gfxCreate(1, 64, 64), gfxMap(1, 0, 0), gfxStart(1), gfxWire(1, gfxCodecRemoteFX, gfxFormatXRGB, image.Rect(0, 0, 64, 64), gfxBlock(rfxHeaders(64, 64), rfxFrame(normativeRFX))), gfxEnd(1))
	if g.fb.Pix[0] < 33 || g.fb.Pix[0] > 35 || g.fb.Pix[3] != 255 {
		t.Fatal("RemoteFX did not reach shared framebuffer")
	}
}

func BenchmarkRemoteFX1080p(b *testing.B) {
	d := rfxDecoder{}
	defer d.close()
	dst := testBitmap(1920, 1080)
	data := rfxFrame(tiledRFX(30, 17))
	if err := d.decode(*dst, dst.bounds(), gfxBlock(rfxHeaders(1920, 1080), data)); err != nil {
		b.Fatal(err)
	}
	for range 32 {
		if err := d.decode(*dst, dst.bounds(), data); err != nil {
			b.Fatal(err)
		}
	}
	b.SetBytes(int64(len(dst.pix)))
	b.ReportAllocs()
	for b.Loop() {
		if err := d.decode(*dst, dst.bounds(), data); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzRemoteFX(f *testing.F) {
	f.Add(gfxBlock(rfxHeaders(64, 64), rfxFrame(normativeRFX)))
	f.Add(rfxHeaders(64, 64))
	f.Fuzz(func(t *testing.T, data []byte) {
		d := rfxDecoder{}
		defer d.close()
		dst := testBitmap(64, 64)
		_ = d.decode(*dst, dst.bounds(), data)
	})
}
