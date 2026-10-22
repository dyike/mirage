package rdp

import (
	"slices"
	"testing"
)

func TestProgressiveSRLSpecSignsAndMaximumMagnitude(t *testing.T) {
	// MS-RDPEGFX 4.1.2.1.2: -13, +15 (maximum for four bits, no
	// terminating one), -3, then a zero run crossing the band boundary.
	data := rfxBits("10 1 0000000000001 1 0 00000000000000 1 1 001 0 0")
	d := newSRL(append(data, 0))
	for i, want := range []int32{-13, 15, -3, 0, 0} {
		nBits := 4
		if i >= 3 {
			nBits = 2
		}
		got, err := d.next(nBits)
		if err != nil || got != want {
			t.Fatalf("SRL %d: %d != %d, %v", i, got, want, err)
		}
	}
	// A magnitude of one with a one-bit upgrade contains only the sign.
	d = newSRL(rfxBits("10 0 1 1"))
	a, err := d.next(1)
	if err != nil || a != 1 {
		t.Fatal(a, err)
	}
	b, err := d.next(1)
	if err != nil || b != -1 {
		t.Fatal(b, err)
	}
	for _, nBits := range []int{0, 24} {
		if _, err := d.next(nBits); err == nil {
			t.Fatal("invalid bit count")
		}
	}
	d = newSRL(nil)
	if _, err := d.next(2); err == nil {
		t.Fatal("truncated SRL")
	}
}

func TestProgressiveOddDWTAndExtrapolatedEdge(t *testing.T) {
	var out [5]int32
	progressiveLine(out[:], []int32{10, 20, 30}, []int32{2, 4}, 3, 2, 5)
	if !slices.Equal(out[:], []int32{8, 16, 17, 29, 26}) {
		t.Fatal("odd 5/3 line", out)
	}
	var coeff, scratch [4096]int32
	for i := 4015; i < 4096; i++ {
		coeff[i] = 96
	}
	progressiveInverseDWT(coeff[:], scratch[:])
	for i, v := range coeff {
		if v != 96 {
			t.Fatalf("constant tile at %d: %d", i, v)
		}
	}
	// At the outer boundary the missing high coefficient is zero, and
	// the last synthetic low coefficient is only needed by the final odd
	// pixel. Its value must affect pixel 63 without writing pixel 64.
	low, high := make([]int32, 33), make([]int32, 31)
	low[32] = 20
	var edge [65]int32
	edge[64] = 999
	progressiveLine(edge[:64], low, high, 33, 31, 64)
	if edge[63] != 10 || edge[64] != 999 {
		t.Fatal("extrapolated boundary", edge[63:])
	}
}

func TestProgressiveFirstDifferenceAndRawUpgrade(t *testing.T) {
	var current, decoded [4096]int32
	var sign [4096]int8
	var positions [10]byte
	for i := range positions {
		positions[i] = 3
	}
	for i := range decoded {
		decoded[i] = 1
	}
	decoded[0] = -2
	if err := firstProgressiveComponent(current[:], sign[:], decoded[:], positions, true, false); err != nil {
		t.Fatal(err)
	}
	if current[0] != -8 || sign[0] != -1 || current[1] != 4 || sign[1] != 1 || current[4015] != 4 || current[4016] != 8 || sign[4015] != 0 {
		t.Fatal("initial progressive state")
	}
	before, after := positions, positions
	after[0] = 2 // HL1 upgraded by one bit
	raw := make([]byte, (1023+7)/8)
	for i := range raw {
		raw[i] = 255
	}
	if err := upgradeProgressiveComponent(current[:], sign[:], before, after, true, nil, raw); err != nil {
		t.Fatal(err)
	}
	if current[0] != -10 || current[1] != 6 || current[1022] != 6 || current[1023] != 4 {
		t.Fatal("raw upgrade applied to wrong band")
	}
	clear(decoded[:])
	decoded[0] = 1
	if err := firstProgressiveComponent(current[:], sign[:], decoded[:], positions, true, true); err != nil {
		t.Fatal(err)
	}
	if current[0] != -6 || sign[0] != 1 || sign[1] != 0 {
		t.Fatal("difference reference or first-pass sign")
	}
	// Original tiles clear the old reference even if the prior tile had
	// not reached full quality.
	clear(decoded[:])
	if err := firstProgressiveComponent(current[:], sign[:], decoded[:], positions, true, false); err != nil {
		t.Fatal(err)
	}
	for _, v := range current {
		if v != 0 {
			t.Fatal("original tile retained old reference")
		}
	}
}

func TestProgressiveUpgradeRejectsMissingBitsAndQualityRegression(t *testing.T) {
	var current [4096]int32
	var sign [4096]int8
	var before, after [10]byte
	before[0], after[0] = 2, 1
	if upgradeProgressiveComponent(current[:], sign[:], before, after, false, nil, nil) == nil {
		t.Fatal("missing SRL accepted")
	}
	before[0], after[0] = 1, 2
	if upgradeProgressiveComponent(current[:], sign[:], before, after, false, nil, nil) == nil {
		t.Fatal("quality regression accepted")
	}
	for _, v := range []struct {
		value    int32
		position byte
	}{{1 << 24, 2}, {1, 25}} {
		if _, err := progressiveScale(v.value, v.position); err == nil {
			t.Fatal("unsafe coefficient arithmetic accepted")
		}
	}
}

func TestProgressiveFirstAndUpgradeAllocs(t *testing.T) {
	var current, decoded [4096]int32
	var sign [4096]int8
	var pos [10]byte
	for i := range pos {
		pos[i] = 1
	}
	if n := testing.AllocsPerRun(100, func() {
		clear(decoded[:])
		if firstProgressiveComponent(current[:], sign[:], decoded[:], pos, true, false) != nil {
			panic("first")
		}
		if upgradeProgressiveComponent(current[:], sign[:], pos, pos, true, nil, nil) != nil {
			panic("upgrade")
		}
	}); n != 0 {
		t.Fatal(n)
	}
}

func FuzzProgressiveSRL(f *testing.F) {
	f.Add(byte(4), rfxBits("10 1 0000000000001 1 0 00000000000000"))
	f.Fuzz(func(t *testing.T, n byte, data []byte) {
		d := newSRL(data)
		for range 4096 {
			v, err := d.next(int(n))
			if err != nil {
				return
			}
			if v <= -(1<<min(n, 23)) || v >= 1<<min(n, 23) {
				t.Fatal("SRL magnitude out of range")
			}
		}
	})
}

func BenchmarkProgressiveInverseDWT(b *testing.B) {
	var coeff, scratch, work [4096]int32
	for i := range coeff {
		coeff[i] = int32(i*7919%511) - 255
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		work = coeff
		progressiveInverseDWT(work[:], scratch[:])
	}
}
