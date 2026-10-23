package rdp

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

func TestGFXFrameAcknowledgementUsesBytes(t *testing.T) {
	// Header, backlog 65536 BYTES, frameId 0x12345678, 9 decoded frames.
	want := []byte{0x0d, 0, 0, 0, 20, 0, 0, 0, 0, 0, 1, 0, 0x78, 0x56, 0x34, 0x12, 9, 0, 0, 0}
	got := appendFrameAcknowledgement(nil, 0x12345678, 9, 65536)
	if !bytes.Equal(got, want) {
		t.Fatalf("frame acknowledgement = %x, want %x", got, want)
	}
	for _, tc := range []struct {
		pending uint64
		want    uint32
	}{
		{0, 0}, {1, 1}, {65536, 65536},
		{0xfffffffe, 0xfffffffe}, {0xffffffff, 0xfffffffe}, {math.MaxUint64, 0xfffffffe},
	} {
		// Appending must preserve an existing transport/channel prefix.
		got := appendFrameAcknowledgement([]byte{0xab}, 0, math.MaxUint32, tc.pending)
		if got[0] != 0xab || len(got) != 21 || binary.LittleEndian.Uint32(got[9:13]) != tc.want ||
			binary.LittleEndian.Uint32(got[17:]) != math.MaxUint32 {
			t.Fatalf("backlog %d encoded as %x", tc.pending, got)
		}
	}
}

func TestGFXFrameAcknowledgementSteadyStateAllocations(t *testing.T) {
	buf := make([]byte, 0, 20)
	if allocs := testing.AllocsPerRun(100, func() {
		buf = appendFrameAcknowledgement(buf[:0], 1, 1, 65536)
	}); allocs != 0 {
		t.Fatalf("frame acknowledgement allocated %.0f times", allocs)
	}
}

func BenchmarkGFXFrameAcknowledgement(b *testing.B) {
	buf := make([]byte, 0, 20)
	b.ReportAllocs()
	for b.Loop() {
		buf = appendFrameAcknowledgement(buf[:0], 1, 1, 65536)
	}
}
