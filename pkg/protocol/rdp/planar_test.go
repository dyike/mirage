package rdp

import (
	"bytes"
	"image"
	"testing"
)

func TestPlanarNormativeRLE(t *testing.T) {
	// MS-RDPEGDI 3.1.9.2 example: absolute first scanline, then signed
	// zigzag deltas against the preceding decoded scanline.
	data := []byte{0x13, 0xff, 0x20, 0xfe, 0xfd, 0x60, 1, 0x7d, 0xf5, 0xc2, 0x9a, 0x38, 0x60, 1, 0x67, 0x8b, 0xa3, 0x78, 0xaf}
	want := []byte{255, 255, 255, 255, 254, 253, 254, 192, 132, 96, 75, 25, 253, 140, 62, 14, 135, 193}
	got := make([]byte, 18)
	if rest, err := planarPlane(got, data, 6, 3); err != nil || len(rest) != 0 || !bytes.Equal(got, want) {
		t.Fatalf("plane %v, %v", got, err)
	}
	long := make([]byte, 100)
	if _, err := planarPlane(long, []byte{0x1f, 'A', 0xf2, 0x52}, 100, 1); err != nil || !bytes.Equal(long, bytes.Repeat([]byte{'A'}, 100)) {
		t.Fatalf("run continuation: %v", err)
	}
	// Each new row starts with a zero delta, rather than retaining the
	// previous row's final delta. Within a row the last RAW delta persists.
	if _, err := planarPlane(got[:6], []byte{0x30, 10, 20, 30, 0x12, 1, 3}, 3, 2); err == nil {
		t.Fatal("accepted a run exceeding a scanline")
	}
}

func TestPlanarRawOrientationAndAlpha(t *testing.T) {
	d := planarDecoder{}
	data := []byte{0, 1, 2, 3, 4, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120}
	for _, bottomUp := range []bool{false, true} {
		for _, alpha := range []bool{false, true} {
			b := testBitmap(4, 4)
			b.alpha = alpha
			before := bytes.Clone(b.pix)
			r := image.Rect(1, 1, 3, 3)
			if err := d.decode(b, r, data, bottomUp, false); err != nil {
				t.Fatal(err)
			}
			for y := 0; y < 4; y++ {
				for x := 0; x < 4; x++ {
					at := (y*4 + x) * 4
					want := before[at : at+4]
					if image.Pt(x, y).In(r) {
						sy := y - 1
						if bottomUp {
							sy = 1 - sy
						}
						i := sy*2 + x - 1
						a := byte(255)
						if alpha {
							a = data[1+i]
						}
						want = []byte{data[13+i], data[9+i], data[5+i], a}
					}
					if !bytes.Equal(b.pix[at:at+4], want) {
						t.Fatalf("pixel %d,%d: %v != %v", x, y, b.pix[at:at+4], want)
					}
				}
			}
		}
	}
	b := testBitmap(2, 2)
	if err := d.decode(b, b.bounds(), append(data, 99), false, false); err != nil {
		t.Fatal("optional pad", err)
	}
	noAlpha := append([]byte{0x20}, data[5:]...)
	if err := d.decode(b, b.bounds(), noAlpha, false, false); err != nil {
		t.Fatal(err)
	}
	for i := 3; i < len(b.pix); i += 4 {
		if b.pix[i] != 255 {
			t.Fatal("missing alpha was not opaque")
		}
	}
}

func TestPlanarYCoCg(t *testing.T) {
	d := planarDecoder{}
	b := testBitmap(2, 1)
	data := []byte{0x21, 100, 200, 10, 250, 20, 230}
	want := []byte{70, 120, 90, 255, 232, 174, 220, 255}
	if err := d.decode(b, b.bounds(), data, false, false); err != nil || !bytes.Equal(b.pix, want) {
		t.Fatalf("YCoCg %v %v", b.pix, err)
	}
	if err := d.decode(b, b.bounds(), data, false, true); err != nil {
		t.Fatal(err)
	}
	if b.pix[0] != 90 || b.pix[2] != 70 || b.pix[4] != 220 || b.pix[6] != 232 {
		t.Fatal("24-bpp swap")
	}
	for _, header := range []byte{0x22, 0x27} {
		co := byte(64)
		if header == 0x27 {
			co = 2
		}
		if err := d.decode(b, image.Rect(0, 0, 1, 1), []byte{header, 128, co, 0}, false, false); err != nil || !bytes.Equal(b.pix[:4], []byte{255, 128, 0, 255}) {
			t.Fatalf("CLL %x: %v %v", header, b.pix[:4], err)
		}
	}
	b = testBitmap(3, 3)
	data = append([]byte{0x29}, bytes.Repeat([]byte{100}, 9)...)
	data = append(data, 2, 4, 6, 8, 0, 0, 0, 0)
	if err := d.decode(b, b.bounds(), data, false, false); err != nil {
		t.Fatal(err)
	}
	for y := range 3 {
		for x := range 3 {
			co := byte(2 + (y/2*2+x/2)*2)
			i := (y*3 + x) * 4
			if !bytes.Equal(b.pix[i:i+4], []byte{100 - co, 100, 100 + co, 255}) {
				t.Fatalf("subsample %d,%d: %v", x, y, b.pix[i:i+4])
			}
		}
	}
}

func TestPlanarRLEAndMalformed(t *testing.T) {
	d := planarDecoder{}
	b := testBitmap(6, 3)
	data := []byte{0x10, 0x15, 255, 6, 6, 0x15, 10, 6, 6, 0x15, 20, 6, 6, 0x15, 30, 6, 6}
	if err := d.decode(b, b.bounds(), data, false, false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b.pix, bytes.Repeat([]byte{30, 20, 10, 255}, 18)) {
		t.Fatal("RLE pixels", b.pix)
	}
	for _, bad := range [][]byte{nil, {0x28}, {0x20}, {0x30, 0}, {0x30, 7}, data[:len(data)-1], append(bytes.Clone(data), 0)} {
		before := bytes.Clone(b.pix)
		if d.decode(b, b.bounds(), bad, false, false) == nil || !bytes.Equal(b.pix, before) {
			t.Fatalf("invalid stream modified output: %x", bad)
		}
	}
	if allocs := testing.AllocsPerRun(100, func() {
		if d.decode(b, b.bounds(), data, false, false) != nil {
			panic("decode")
		}
	}); allocs != 0 {
		t.Fatal("RLE allocations", allocs)
	}
}

// A zero-valued RLE plane, with exact scanline run boundaries.
func zeroPlanarPlane(w, h int) []byte {
	var row []byte
	for n := w; n > 0; {
		run := min(n, 47)
		switch {
		case run < 3:
			row = append(row, byte(run<<4))
			row = append(row, make([]byte, run)...)
		case run < 16:
			row = append(row, byte(run))
		case run < 32:
			row = append(row, byte((run-16)<<4|1))
		default:
			row = append(row, byte((run-32)<<4|2))
		}
		n -= run
	}
	return bytes.Repeat(row, h)
}

func BenchmarkPlanar(b *testing.B) {
	for _, rle := range []bool{false, true} {
		name := "Raw"
		data := append([]byte{0x20}, make([]byte, 1920*1080*3)...)
		if rle {
			name = "RLE"
			data = append([]byte{0x30}, bytes.Repeat(zeroPlanarPlane(1920, 1080), 3)...)
		}
		b.Run(name, func(b *testing.B) {
			d := planarDecoder{}
			dst := testBitmap(1920, 1080)
			if err := d.decode(dst, dst.bounds(), data, false, false); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(dst.pix)))
			for b.Loop() {
				if err := d.decode(dst, dst.bounds(), data, false, false); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func FuzzPlanar(f *testing.F) {
	f.Add(byte(1), byte(1), []byte{0x20, 10, 20, 30})
	f.Add(byte(5), byte(2), []byte{0x30, 6, 6, 6, 6, 6, 6, 6, 6, 6})
	f.Fuzz(func(t *testing.T, ww, hh byte, data []byte) {
		w, h := int(ww%32)+1, int(hh%32)+1
		dst := testBitmap(w, h)
		before := bytes.Clone(dst.pix)
		d := planarDecoder{}
		if err := d.decode(dst, dst.bounds(), data, false, false); err != nil && !bytes.Equal(before, dst.pix) {
			t.Fatal("malformed stream modified output")
		}
	})
}
