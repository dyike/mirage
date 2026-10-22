package rdp

import (
	"bytes"
	"image"
	"testing"
)

func TestAlphaRawAndRLE(t *testing.T) {
	for _, data := range [][]byte{{0x4c, 0x41, 0, 0, 0, 128, 255, 255}, {0x4c, 0x41, 1, 0, 0, 1, 128, 1, 255, 2}, {0x4c, 0x41, 1, 0, 99, 0, 0, 255, 1, 0, 128, 1, 255, 255, 255, 255, 2, 0, 0, 0}} {
		b := testBitmap(4, 3)
		before := bytes.Clone(b.pix)
		r := image.Rect(1, 1, 3, 3)
		if err := decodeAlpha(b, r, data); err != nil {
			t.Fatal(err)
		}
		want := bytes.Clone(before)
		for i, a := range []byte{0, 128, 255, 255} {
			want[((i/2+1)*4+i%2+1)*4+3] = a
		}
		if !bytes.Equal(b.pix, want) {
			t.Fatalf("Alpha changed RGB or incorrect opacity: %x", b.pix)
		}
		b.alpha = false
		if err := decodeAlpha(b, r, data); err != nil {
			t.Fatal(err)
		}
		for y := 1; y < 3; y++ {
			for x := 1; x < 3; x++ {
				if b.pix[(y*4+x)*4+3] != 255 {
					t.Fatal("XRGB alpha")
				}
			}
		}
		if allocs := testing.AllocsPerRun(100, func() {
			if decodeAlpha(b, r, data) != nil {
				panic("alpha")
			}
		}); allocs != 0 {
			t.Fatal(allocs)
		}
	}
}

func TestAlphaRejectsMalformedBeforeWriting(t *testing.T) {
	b := testBitmap(2, 2)
	for _, data := range [][]byte{nil, {0, 0, 0, 0}, {0x4c, 0x41, 0, 0, 1, 2, 3}, {0x4c, 0x41, 0, 0, 1, 2, 3, 4, 5}, {0x4c, 0x41, 1, 0, 7, 3}, {0x4c, 0x41, 1, 0, 7, 5}, {0x4c, 0x41, 1, 0, 7, 255}, {0x4c, 0x41, 1, 0, 7, 255, 255, 255, 4, 0}, {0x4c, 0x41, 1, 0, 7, 4, 8}} {
		before := bytes.Clone(b.pix)
		if decodeAlpha(b, b.bounds(), data) == nil || !bytes.Equal(before, b.pix) {
			t.Fatalf("bad alpha stream %x", data)
		}
	}
}

func FuzzAlpha(f *testing.F) {
	f.Add([]byte{0x4c, 0x41, 1, 0, 255, 4})
	f.Fuzz(func(t *testing.T, data []byte) {
		b := testBitmap(2, 2)
		before := bytes.Clone(b.pix)
		if err := decodeAlpha(b, b.bounds(), data); err != nil && !bytes.Equal(before, b.pix) {
			t.Fatal("invalid alpha modified output")
		}
		for i := range b.pix {
			if i%4 != 3 && b.pix[i] != before[i] {
				t.Fatal("alpha modified colors")
			}
		}
	})
}
