package rdp

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
)

// bitsSegment turns the spec's written bit strings into transport bytes.
// It does not implement compression or share a code table with the decoder.
func bitsSegment(bits string) []byte {
	bits = strings.Join(strings.Fields(bits), "")
	b := make([]byte, 1+(len(bits)+7)/8+1)
	b[0] = 0x24
	for i, c := range bits {
		if c == '1' {
			b[1+i/8] |= 1 << (7 - i%8)
		} else if c != '0' {
			panic("invalid test bit")
		}
	}
	b[len(b)-1] = byte((-len(bits)) & 7)
	return b
}

func zgSingle(segment []byte) []byte { return append([]byte{0xe0}, segment...) }

func zgMultipart(segments ...[]byte) []byte {
	b := []byte{0xe1, byte(len(segments)), byte(len(segments) >> 8), 0, 0, 0, 0}
	size := uint32(0)
	for _, s := range segments {
		b = binary.LittleEndian.AppendUint32(b, uint32(len(s)))
		b = append(b, s...)
		if s[0] != 4 {
			panic("test helper expects raw segments")
		}
		size += uint32(len(s) - 1)
	}
	binary.LittleEndian.PutUint32(b[3:], size)
	return b
}

func TestZGFXSpecBitStreamExamples(t *testing.T) {
	for _, tc := range []struct {
		bits string
		want []byte
	}{
		{"0 0100 1001", []byte{0x49}},
		{"0 0100 1001 10001 00001 110 001", bytes.Repeat([]byte{0x49}, 10)},
		{"11000 11001 110100 110101 110110 1101110 1111100 1111101 11111100 11111111", []byte{0, 1, 2, 3, 255, 4, 64, 128, 12, 102}},
		// Raw run length=3, 7 alignment bits, ABC, then a short literal 0.
		{"10001 00000 000000000000011 0000000 01000001 01000010 01000011 11000", []byte{'A', 'B', 'C', 0}},
	} {
		d := zgDecoder{limit: 1 << 20}
		got, err := d.decode(zgSingle(bitsSegment(tc.bits)))
		if err != nil || !bytes.Equal(got, tc.want) {
			t.Fatalf("bits %s => %x, %v, want %x", tc.bits, got, err, tc.want)
		}
	}
}

func TestZGFXHistoryIncludesRawSegmentsAndCrossesRing(t *testing.T) {
	d := zgDecoder{limit: 65535}
	if _, err := d.decode(zgSingle(append([]byte{4}, []byte("abcdef")...))); err != nil {
		t.Fatal(err)
	}
	got, err := d.decode(zgSingle(bitsSegment("10001 00110 0"))) // distance 6, length 3
	if err != nil || string(got) != "abc" {
		t.Fatalf("raw history match = %q, %v", got, err)
	}
	d = zgDecoder{limit: 65535}
	raw := make([]byte, 65536)
	raw[0] = 4
	for i := 1; i < len(raw); i++ {
		raw[i] = byte(i - 1)
	}
	const count = 41
	for range count {
		if _, err := d.decode(zgSingle(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if d.valid != zgHistorySize || d.index != (count*65535)%zgHistorySize {
		t.Fatal("history ring did not wrap")
	}
	bits := "10111101" + fmt.Sprintf("%021b", zgHistorySize-2414240) + "0"
	got, err = d.decode(zgSingle(bitsSegment(bits)))
	want := make([]byte, 3)
	for i := range want {
		want[i] = byte((count*65535 - zgHistorySize + i) % 65535)
	}
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("maximum-distance ring match = %x, %v, want %x", got, err, want)
	}
}

func TestZGFXMatchLengthsAndMaximumSegment(t *testing.T) {
	for _, n := range []int{3, 4, 7, 8, 15, 16, 31, 32, 63, 64, 127, 128, 8191, 32767, 32768, 65534} {
		length := "0"
		if n != 3 {
			extra := 2
			for 1<<(extra+1) <= n {
				extra++
			}
			length = strings.Repeat("1", extra-1) + "0" + fmt.Sprintf("%0*b", extra, n-(1<<extra))
		}
		d := zgDecoder{limit: 65535}
		bits := "0 01001001 10001 00001 " + length
		got, err := d.decode(zgSingle(bitsSegment(bits)))
		if err != nil || !bytes.Equal(got, bytes.Repeat([]byte{0x49}, n+1)) {
			t.Fatalf("match length=%d: len=%d, %v", n, len(got), err)
		}
	}
	// One literal plus a 65535-byte match must exceed the per-segment cap.
	d := zgDecoder{limit: 1 << 20}
	if _, err := d.decode(zgSingle(bitsSegment("0 01001001 10001 00001 111111111111110 111111111111111"))); err == nil {
		t.Fatal("accepted over-expanded segment")
	}
}

func TestZGFXMultipartAndMalformedStreams(t *testing.T) {
	wire := zgMultipart(append([]byte{4}, []byte("abc")...), append([]byte{4}, []byte("def")...))
	d := zgDecoder{limit: 128}
	got, err := d.decode(wire)
	if err != nil || string(got) != "abcdef" {
		t.Fatalf("multipart: %q, %v", got, err)
	}
	for n := 0; n < len(wire); n++ {
		d := zgDecoder{limit: 128}
		if _, err := d.decode(wire[:n]); err == nil {
			t.Fatalf("accepted truncated multipart at %d", n)
		}
	}
	for _, bad := range [][]byte{
		{0xe2, 4}, {0xe0, 6}, {0xe0, 0x84}, {0xe0, 0x24}, {0xe0, 0x24, 8}, {0xe0, 0x24, 1},
		zgSingle(bitsSegment("10000")), zgSingle(bitsSegment("10111110")),
		zgSingle(bitsSegment("0 00000000")),                  // reserved long encoding of zero
		zgSingle(bitsSegment("10001 00001 0")),               // before any valid history
		zgSingle(bitsSegment("10001 00000 111111111111111")), // truncated raw run
		append(bytes.Clone(wire), 0),
	} {
		d := zgDecoder{limit: 128}
		if got, err := d.decode(bad); err == nil || got != nil {
			t.Fatalf("accepted malformed ZGFX %x", bad)
		}
		if _, err := d.decode(zgSingle([]byte{4, 'a'})); err == nil {
			t.Fatal("reused failed compression context")
		}
	}
	for _, at := range []int{1, 3, 7} {
		bad := bytes.Clone(wire)
		bad[at]++
		d := zgDecoder{limit: 128}
		if _, err := d.decode(bad); err == nil {
			t.Fatalf("accepted wrong multipart count/size at %d", at)
		}
	}
	d = zgDecoder{limit: 5}
	if _, err := d.decode(wire); err == nil {
		t.Fatal("ignored decompression budget")
	}
}

func TestZGFXZeroAllocationsAfterWarmup(t *testing.T) {
	for _, wire := range [][]byte{
		zgSingle(append([]byte{4}, make([]byte, 65535)...)),
		zgSingle(bitsSegment("0 01001001 10001 00001 111111111111110 111111111111110")),
		zgMultipart(append([]byte{4}, make([]byte, 65535)...), append([]byte{4}, make([]byte, 65535)...)),
	} {
		d := zgDecoder{limit: 1 << 20}
		if _, err := d.decode(wire); err != nil {
			t.Fatal(err)
		}
		allocs := testing.AllocsPerRun(100, func() {
			if _, err := d.decode(wire); err != nil {
				panic(err)
			}
		})
		if allocs != 0 {
			t.Fatalf("ZGFX allocs/op = %g", allocs)
		}
	}
}

func FuzzZGFX(f *testing.F) {
	f.Add(zgSingle(bitsSegment("0 0100 1001 10001 00001 110 001")))
	f.Add(zgMultipart([]byte{4, 'a'}, []byte{4, 'b'}))
	f.Add(zgSingle(bitsSegment("10001 00000 000000000000011 0000000 01000001 01000010 01000011")))
	d := zgDecoder{limit: 1 << 16}
	f.Fuzz(func(t *testing.T, b []byte) {
		// Reset validity without clearing backing storage. Invalid initial
		// lookbacks must never expose data from the previous fuzz input.
		d.failed, d.valid, d.index = false, 0, 0
		out, err := d.decode(b)
		if err == nil && len(out) > d.limit {
			t.Fatal("decompression budget exceeded")
		}
	})
}

func BenchmarkZGFX(b *testing.B) {
	for _, mode := range []string{"raw", "match"} {
		b.Run(mode, func(b *testing.B) {
			wire := zgSingle(append([]byte{4}, make([]byte, 65535)...))
			if mode == "match" {
				wire = zgSingle(bitsSegment("0 01001001 10001 00001 111111111111110 111111111111110"))
			}
			d := zgDecoder{limit: 1 << 20}
			if _, err := d.decode(wire); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(65535)
			for b.Loop() {
				if _, err := d.decode(wire); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
