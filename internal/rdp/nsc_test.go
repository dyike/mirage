package rdp

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"testing"
)

func TestNSCNormativeImage(t *testing.T) {
	// MS-RDPNSC section 4, 15x10: all four compressed planes, padded
	// subsampled chroma. Compare the entire normative 600-byte BGRA image.
	data := unhex("71000000070000000b000000070000000301000063630164640063630264640063630064640163630164640163630164640063630064640163630064640c63630064640c63630064640c63630064640c6364640463646363006464036364640363630064636300646403656364640163646400656464066364640063630064640464656565222222222222223737193637370637373737ffff90ffffffff")
	b := testBitmap(15, 10)
	d := nscDecoder{}
	if err := d.decode(b, b.bounds(), data, false); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(b.pix)); got != "a6020ebbad8603a4c7687bc2cdaa77229907833d1aa2bfce058e6a6732610095" {
		t.Fatal("normative image hash", got)
	}
	if n := testing.AllocsPerRun(100, func() {
		if d.decode(b, b.bounds(), data, false) != nil {
			panic("nsc")
		}
	}); n != 0 {
		t.Fatal(n)
	}
}

func TestNSCPlaneRunsAndLiteralTail(t *testing.T) {
	for _, v := range []struct{ src, want []byte }{
		{[]byte("ABCDD1TT2GFRR9ABCD"), []byte("ABCDDDTTTTGFRRRRRRRRRRRABCD")},
		{[]byte{7, 7, 255, 0x2c, 1, 0, 0, 1, 2, 3, 4}, append(bytes.Repeat([]byte{7}, 300), 1, 2, 3, 4)},
	} {
		src := bytes.Clone(v.src)
		// The specification's ANSI illustration prints numeric run lengths
		// as digits. On the wire they are byte values, not ASCII digits.
		if src[0] == 'A' {
			for i, c := range src {
				if c >= '0' && c <= '9' {
					src[i] = c - '0'
				}
			}
		}
		out := make([]byte, len(v.want))
		if err := nscPlane(out, src); err != nil || !bytes.Equal(out, v.want) {
			t.Fatalf("RLE %q: %q %v", src, out, err)
		}
	}
	for _, src := range [][]byte{nil, {1}, {1, 1, 255, 0, 0, 0, 0, 1, 2, 3, 4}, {1, 1, 99, 1, 2, 3, 4}, {1, 1, 255, 0, 1, 2, 3, 4}, {1, 1, 0, 1, 2, 3, 4}} {
		if err := nscPlane(make([]byte, 16), src); err == nil {
			t.Fatalf("malformed RLE %x", src)
		}
	}
}

func TestNSCRawAlphaAndOrientation(t *testing.T) {
	d := nscDecoder{}
	data := append(gfxDwords(4, 4, 4, 4), 1, 0, 0, 0)
	data = append(data, 100, 110, 120, 130, 10, 10, 10, 10, 20, 20, 20, 20, 1, 2, 3, 4)
	b := testBitmap(2, 2)
	if err := d.decode(b, b.bounds(), data, false); err != nil {
		t.Fatal(err)
	}
	want := []byte{70, 120, 90, 1, 80, 130, 100, 2, 90, 140, 110, 3, 100, 150, 120, 4}
	if !bytes.Equal(b.pix, want) {
		t.Fatal("raw planes", b.pix)
	}
	if err := d.decode(b, b.bounds(), data, true); err != nil || !bytes.Equal(b.pix, append(bytes.Clone(want[8:]), want[:8]...)) {
		t.Fatal("bottom-up", err, b.pix)
	}
	noAlpha := append(gfxDwords(4, 4, 4, 0), data[16:32]...)
	if err := d.decode(b, b.bounds(), noAlpha, false); err != nil {
		t.Fatal(err)
	}
	for i := 3; i < len(b.pix); i += 4 {
		if b.pix[i] != 255 {
			t.Fatal("missing alpha")
		}
	}
	for _, bad := range [][]byte{nil, data[:19], data[:len(data)-1], append(bytes.Clone(data), 0)} {
		before := bytes.Clone(b.pix)
		if d.decode(b, b.bounds(), bad, false) == nil || !bytes.Equal(before, b.pix) {
			t.Fatal("malformed NSC wrote pixels")
		}
	}
	if d.decode(b, image.Rect(0, 0, 3, 1), data, false) == nil {
		t.Fatal("bounds")
	}
}

func FuzzNSC(f *testing.F) {
	f.Add(append(append(gfxDwords(4, 4, 4, 0), 1, 0, 0, 0), make([]byte, 12)...))
	f.Fuzz(func(t *testing.T, data []byte) {
		b := testBitmap(2, 2)
		before := bytes.Clone(b.pix)
		d := nscDecoder{}
		if d.decode(b, b.bounds(), data, false) != nil && !bytes.Equal(before, b.pix) {
			t.Fatal("invalid NSC wrote pixels")
		}
	})
}
