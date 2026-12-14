package rdp

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"testing/iotest"
)

func TestPacketReaderMixedAndFragmented(t *testing.T) {
	packets := [][]byte{
		{3, 0, 0, 8, 2, 0xf0, 0x80, 0x64},
		{0, 5, 0x20, 0x01, 0x02},
		{0, 0x80, 6, 0x30, 0x03, 0x04},
		{3, 0, 0, 7, 2, 0xf0, 0x80},
	}
	stream := bytes.Join(packets, nil)
	r := &packetReader{r: iotest.OneByteReader(bytes.NewReader(stream))}
	for i, want := range packets {
		got, err := r.next()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.raw, want) || got.fastPath != (want[0] != 3) || got.header != want[0] {
			t.Fatalf("packet %d = %+v, want %x", i, got, want)
		}
		headerSize := 4
		if got.fastPath {
			headerSize = 2
			if want[1]&0x80 != 0 {
				headerSize = 3
			}
		}
		if !bytes.Equal(got.payload, want[headerSize:]) {
			t.Fatalf("packet %d payload = %x", i, got.payload)
		}
	}
	if _, err := r.next(); !errors.Is(err, io.EOF) {
		t.Fatalf("end of stream = %v", err)
	}
}

func TestPacketReaderRejectsInvalidAndTruncatedPackets(t *testing.T) {
	for _, tc := range []struct {
		name string
		wire []byte
		want error
	}{
		{"EOF", nil, io.EOF},
		{"partial header", []byte{3}, io.ErrUnexpectedEOF},
		{"partial TPKT length", []byte{3, 0, 0}, io.ErrUnexpectedEOF},
		{"TPKT reserved", []byte{3, 1}, errPacketHeader},
		{"TPKT zero length", []byte{3, 0, 0, 0}, errPacketLength},
		{"TPKT short length", []byte{3, 0, 0, 6}, errPacketLength},
		{"TPKT partial payload", []byte{3, 0, 0, 8, 2, 0xf0, 0x80}, io.ErrUnexpectedEOF},
		{"TPKT missing payload", []byte{3, 0, 0, 7}, io.ErrUnexpectedEOF},
		{"fast-path reserved action", []byte{1, 2}, errPacketHeader},
		{"fast-path short length", []byte{0, 1}, errPacketLength},
		{"fast-path missing long length", []byte{0, 0x80}, io.ErrUnexpectedEOF},
		{"fast-path short long length", []byte{0, 0x80, 2}, errPacketLength},
		{"fast-path partial payload", []byte{0, 5, 1}, io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &packetReader{r: bytes.NewReader(tc.wire)}
			if got, err := r.next(); !errors.Is(err, tc.want) || got.raw != nil {
				t.Fatalf("packet = %+v, error = %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestPacketSizeLimits(t *testing.T) {
	for _, tc := range []struct {
		name   string
		header []byte
		size   int
	}{
		{"TPKT", []byte{3, 0, 0xff, 0xff}, maxPacketSize},
		{"fast-path", []byte{0, 0xff, 0xff}, 32767},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire := make([]byte, tc.size)
			copy(wire, tc.header)
			wire[len(wire)-1] = 0xab
			r := &packetReader{r: bytes.NewReader(wire)}
			got, err := r.next()
			if err != nil || !bytes.Equal(got.raw, wire) {
				t.Fatalf("maximum-size packet: length %d, error %v", len(got.raw), err)
			}
		})
	}
	token := []byte{0xaa}
	for _, size := range []int{0, 1, 2, maxPacketSize - 3} {
		if got, err := appendTPKT(token, make([]byte, size)); !errors.Is(err, errPacketLength) || !bytes.Equal(got, token) {
			t.Fatalf("invalid payload length %d changed output or was accepted", size)
		}
	}
	for _, size := range []int{3, maxPacketSize - 4} {
		payload := bytes.Repeat([]byte{0x5a}, size)
		wire, err := appendTPKT(nil, payload)
		if err != nil {
			t.Fatal(err)
		}
		r := &packetReader{r: bytes.NewReader(wire)}
		got, err := r.next()
		if err != nil || !bytes.Equal(got.payload, payload) {
			t.Fatalf("TPKT payload length %d did not round trip: %v", size, err)
		}
	}
}

func TestPacketReaderSteadyStateAllocations(t *testing.T) {
	for _, wire := range [][]byte{{3, 0, 0, 7, 2, 0xf0, 0x80}, {0, 4, 0xab, 0xcd}, {0, 0x80, 4, 0xab}} {
		source := bytes.NewReader(wire)
		r := &packetReader{r: source}
		var readErr error
		allocs := testing.AllocsPerRun(100, func() {
			source.Reset(wire)
			_, readErr = r.next()
		})
		if readErr != nil || allocs != 0 {
			t.Fatalf("framing %x: %v, %.0f allocs/op", wire, readErr, allocs)
		}
	}
}

func FuzzPacketReader(f *testing.F) {
	for _, seed := range [][]byte{{3, 0, 0, 7, 2, 0xf0, 0x80}, {0, 4, 0xab, 0xcd}, {0, 0x80, 4, 0xab}, {3, 0, 0, 0}} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		r := &packetReader{r: bytes.NewReader(data)}
		p, err := r.next()
		if err == nil && (len(p.raw) > len(data) || !bytes.Equal(p.raw, data[:len(p.raw)]) || len(p.payload) > len(p.raw)) {
			t.Fatal("reader returned bytes outside the packet")
		}
	})
}

func BenchmarkPacketReader(b *testing.B) {
	for _, tc := range []struct {
		name   string
		header []byte
		size   int
	}{
		{"TPKT", []byte{3, 0, 0xff, 0xff}, 65535},
		{"fast-path", []byte{0, 0xff, 0xff}, 32767},
	} {
		b.Run(tc.name, func(b *testing.B) {
			wire := make([]byte, tc.size)
			copy(wire, tc.header)
			source := bytes.NewReader(wire)
			r := &packetReader{r: source}
			b.SetBytes(int64(len(wire)))
			b.ReportAllocs()
			for b.Loop() {
				source.Reset(wire)
				if _, err := r.next(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
