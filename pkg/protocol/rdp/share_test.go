package rdp

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func unhex(s string) []byte {
	b, err := hex.DecodeString(strings.Join(strings.Fields(s), ""))
	if err != nil {
		panic(err)
	}
	return b
}

func TestShareAndMCSSynchronizeGolden(t *testing.T) {
	// MS-RDPBCGR 4.1.14, plaintext Synchronize (TLS needs no legacy header).
	want := unhex("16001700ef03ea030100000108001f0000000100ea03")
	got := appendShareData(nil, 0x103ea, 1007, 0x1f, []byte{1, 0, 0xea, 3})
	if !bytes.Equal(got, want) {
		t.Fatalf("Synchronize = %x, want %x", got, want)
	}
	packet, err := appendMCSData(nil, 1007, 1003, got)
	want = append(unhex("0300002402f08064000603eb7016"), want...)
	if err != nil || !bytes.Equal(packet, want) {
		t.Fatalf("MCS SendDataRequest = %x, %v, want %x", packet, err, want)
	}
	// Same envelope as a server indication, to exercise receive framing.
	packet[7] = 0x68
	data, err := parseMCSData(packet[7:])
	if err != nil || data.initiator != 1007 || data.channel != 1003 || !bytes.Equal(data.payload, got) {
		t.Fatalf("MCS = %+v, %v", data, err)
	}
	for n := 0; n < len(packet)-7; n++ {
		if _, err := parseMCSData(packet[7 : 7+n]); err == nil {
			t.Fatalf("accepted truncated MCS data at %d", n)
		}
	}
	for _, pos := range []int{7, 12, 13} {
		bad := bytes.Clone(packet)
		bad[pos] ^= 1
		if _, err := parseMCSData(bad[7:]); err == nil {
			t.Fatalf("accepted invalid choice/segmentation/length at %d", pos)
		}
	}
	share, rest, err := nextShare(append(got, got...))
	if err != nil || len(rest) != len(got) {
		t.Fatalf("coalesced share PDUs: %d, %v", len(rest), err)
	}
	typ, body, err := parseShareData(share, 0x103ea)
	if err != nil || typ != 0x1f || !bytes.Equal(body, []byte{1, 0, 0xea, 3}) {
		t.Fatalf("share data = %x %x, %v", typ, body, err)
	}
	if _, _, err := parseShareData(share, 0x203ea); err == nil {
		t.Fatal("accepted wrong share ID")
	}
	// xrdp 0.10.1 supplies totalLength in both length fields, with ctype=0.
	xrdp := bytes.Clone(got[:22])
	binary.LittleEndian.PutUint16(xrdp[12:], 22)
	binary.LittleEndian.PutUint16(xrdp[16:], 22)
	xshare, _, err := nextShare(xrdp)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := parseShareData(xshare, 0x103ea); err != nil {
		t.Fatalf("xrdp uncompressed lengths: %v", err)
	}
}

func TestShareRejectsInvalidLengthsAndCompression(t *testing.T) {
	valid := unhex("16001700ef03ea030100000108001f0000000100ea03")
	for n := 0; n < len(valid); n++ {
		if _, _, err := nextShare(valid[:n]); err == nil {
			t.Fatalf("accepted truncated share at %d", n)
		}
	}
	for _, mutation := range []struct {
		at    int
		value byte
	}{
		{0, 5}, {2, 7}, {3, 1}, {12, 9}, {15, 0x20}, {15, 0x40}, {16, 1},
	} {
		bad := bytes.Clone(valid)
		bad[mutation.at] = mutation.value
		share, _, err := nextShare(bad)
		if err == nil {
			_, _, err = parseShareData(share, 0x103ea)
		}
		if err == nil {
			t.Fatalf("accepted invalid share field at %d", mutation.at)
		}
	}
	if _, _, err := nextShare([]byte{0, 0x80, 0x99, 0xff}); err != nil {
		t.Fatal("T.128 FlowPDU must be ignored")
	}
	if _, err := parseMCSData([]byte{0x21, 0x80}); err == nil {
		t.Fatal("MCS disconnect not surfaced")
	}
	if err := serverError([]byte{5, 0, 0, 0}); err == nil {
		t.Fatal("ERRINFO not surfaced")
	} else {
		var e *ServerError
		if !errors.As(err, &e) || e.Code != 5 || !strings.Contains(e.Error(), "replaced") {
			t.Fatalf("server error = %v", err)
		}
	}
	if err := serverError(make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
}

func TestMCSDataLongLengthAndZeroAllocations(t *testing.T) {
	for _, n := range []int{0, 127, 128, 32767} {
		body := make([]byte, n)
		storage := make([]byte, 0, 65535)
		packet, err := appendMCSData(storage, 1007, 1003, body)
		if err != nil || int(binary.BigEndian.Uint16(packet[2:])) != len(packet) {
			t.Fatalf("MCS data size %d: %v", n, err)
		}
		packet[7] = 0x68
		if got, err := parseMCSData(packet[7:]); err != nil || len(got.payload) != n {
			t.Fatalf("MCS data roundtrip size %d: %v", n, err)
		}
		allocs := testing.AllocsPerRun(100, func() {
			packet, err = appendMCSData(storage[:0], 1007, 1003, body)
			if err != nil {
				panic(err)
			}
			packet[7] = 0x68
			if _, err := parseMCSData(packet[7:]); err != nil {
				panic(err)
			}
		})
		if allocs != 0 {
			t.Fatalf("MCS data allocs/op = %g", allocs)
		}
	}
	if _, err := appendMCSData(nil, 1007, 1003, make([]byte, 32768)); err == nil {
		t.Fatal("accepted oversized MCS data")
	}
}

func FuzzMCSAndShare(f *testing.F) {
	f.Add(unhex("68000603eb701616001700ef03ea030100000108001f0000000100ea03"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if p, err := parseMCSData(b); err == nil {
			if share, _, err := nextShare(p.payload); err == nil {
				parseShareData(share, 0x103ea)
			}
		}
		nextShare(b)
	})
}

func BenchmarkMCSData(b *testing.B) {
	storage := make([]byte, 0, 65535)
	body := make([]byte, 1608)
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		p, err := appendMCSData(storage[:0], 1007, 1003, body)
		if err != nil {
			b.Fatal(err)
		}
		p[7] = 0x68
		if _, err := parseMCSData(p[7:]); err != nil {
			b.Fatal(err)
		}
	}
}
