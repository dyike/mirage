package rdp

import (
	_ "embed"
	"encoding/binary"
	"slices"
	"testing"
)

// These fixtures are the MS-RDPRFX 4.2.4 input TileSet and the three
// corresponding entropy-decoded coefficient dumps (before LL differencing).
//
//go:embed testdata/rfx-tileset.bin
var normativeRFX []byte

//go:embed testdata/rfx-coefficients.bin
var normativeRFXCoefficients []byte

func rfxTestComponents() [3][]byte {
	b := normativeRFX[27+6:]
	var data [3][]byte
	at := 13
	for i := range 3 {
		n := int(binary.LittleEndian.Uint16(b[7+i*2:]))
		data[i] = b[at : at+n]
		at += n
	}
	return data
}

func TestRLGRNormativeCoefficients(t *testing.T) {
	for component, data := range rfxTestComponents() {
		var got [4096]int32
		if err := decodeRLGR(got[:], data, 4); err != nil {
			t.Fatal(component, err)
		}
		for i, v := range got {
			want := int32(int16(binary.LittleEndian.Uint16(normativeRFXCoefficients[(component*4096+i)*2:])))
			if v != want {
				t.Fatalf("component %d coefficient %d: %d != %d", component, i, v, want)
			}
		}
		if n := testing.AllocsPerRun(100, func() {
			if decodeRLGR(got[:], data, 4) != nil {
				panic("rlgr")
			}
		}); n != 0 {
			t.Fatal(n)
		}
	}
}

func rfxBits(s string) []byte { b := bitsSegment(s); return b[1 : len(b)-1] }

func TestRLGRSignedAndPairModes(t *testing.T) {
	for _, v := range []struct {
		mode byte
		bits string
		want []int32
	}{
		{1, "10000 10 11110 00", []int32{1, -1, 2, 0}},
		{4, "10000 111110 001", []int32{1, -1, 2}},
		{1, "0", []int32{0, 0}},
	} {
		got := make([]int32, len(v.want))
		if err := decodeRLGR(got, rfxBits(v.bits), v.mode); err != nil || !slices.Equal(got, v.want) {
			t.Fatalf("mode %d bits %s: %v %v", v.mode, v.bits, got, err)
		}
	}
	for _, mode := range []byte{0, 1, 4, 5} {
		if decodeRLGR(make([]int32, 4096), nil, mode) == nil {
			t.Fatal("empty stream accepted")
		}
	}
	if decodeRLGR(make([]int32, 1), []byte{0}, 1) == nil {
		t.Fatal("zero run exceeds output")
	}
}

func FuzzRLGR(f *testing.F) {
	f.Add(byte(4), rfxTestComponents()[0])
	f.Add(byte(1), rfxBits("10000 10 11110 00"))
	f.Fuzz(func(t *testing.T, mode byte, data []byte) {
		var out [4096]int32
		if decodeRLGR(out[:], data, mode) == nil {
			for _, v := range out {
				if v < -32768 || v > 32767 {
					t.Fatal("coefficient range")
				}
			}
		}
	})
}

func BenchmarkRLGR(b *testing.B) {
	data := rfxTestComponents()[0]
	var out [4096]int32
	b.SetBytes(4096 * 2)
	b.ReportAllocs()
	for b.Loop() {
		if err := decodeRLGR(out[:], data, 4); err != nil {
			b.Fatal(err)
		}
	}
}
