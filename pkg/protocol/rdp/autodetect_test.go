package rdp

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
	"time"
)

func TestAutoDetectRTTAndBandwidthVectors(t *testing.T) {
	var a autoDetect
	now := time.Unix(1234, 0)
	for _, req := range []string{"00100000060034120100", "00100000060034120110"} {
		got, err := a.handle(unhex(req), now)
		want := unhex("00200000060134120000")
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("RTT response = %x, %v", got, err)
		}
	}
	if _, err := a.handle(unhex("00100000060002001410"), now); err != nil {
		t.Fatal(err)
	}
	if _, err := a.handle(unhex("001000000800030002000300aabbcc"), now); err != nil {
		t.Fatal(err)
	}
	a.received(99999) // ordinary traffic is excluded during connect-time probing
	got, err := a.handle(unhex("00100000080004002b000200ddee"), now.Add(25*time.Millisecond))
	// payload 3+2 and the two 8-byte request headers = 21 bytes.
	want := unhex("002000000e01040003001900000015000000")
	if err != nil || !bytes.Equal(got, want) || a.active {
		t.Fatalf("connect BW result = %x, %v", got, err)
	}
	if _, err := a.handle(unhex("00100000060002001400"), now); err != nil {
		t.Fatal(err)
	}
	a.received(2048)
	// Restart must reset the timer and byte count.
	if _, err := a.handle(unhex("00100000060003001400"), now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	a.received(1024)
	got, err = a.handle(unhex("00100000060004002904"), now.Add(time.Second+10*time.Millisecond))
	want = unhex("002000000e0104000b000a00000000040000")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("post-connect BW result = %x, %v", got, err)
	}
}

func TestAutoDetectNetworkMetricsAndSaturation(t *testing.T) {
	var a autoDetect
	now := time.Unix(1, 0)
	for _, request := range []string{
		"001000000e00010040080500000007000000",         // base=5, avg=7
		"001000000e0002008008e803000009000000",         // bandwidth=1000, avg=9
		"0010000012000300c00806000000d007000008000000", // base=6, bw=2000, avg=8
	} {
		if response, err := a.handle(unhex(request), now); err != nil || response != nil {
			t.Fatalf("network metrics: %v", err)
		}
	}
	if a.baseRTT != 6 || a.bandwidth != 2000 || a.averageRTT != 8 {
		t.Fatalf("metrics = %+v", a)
	}
	a.handle(unhex("00100000060002001400"), now)
	a.addBytes(math.MaxUint64)
	a.addBytes(1)
	response, err := a.handle(unhex("00100000060004002904"), now.Add(time.Duration(math.MaxUint32+1)*time.Millisecond))
	if err != nil || binary.LittleEndian.Uint32(response[10:]) != math.MaxUint32 || binary.LittleEndian.Uint32(response[14:]) != math.MaxUint32 {
		t.Fatalf("unsaturated counters %x, %v", response, err)
	}
}

func TestAutoDetectRejectsInvalidRequests(t *testing.T) {
	for _, request := range []string{
		"", "001000000600000001", "00180000060000000100", "00100000060100000100", // headers
		"0010000007000000010000", "00100000060000001401", // unknown/UDP
		"00100000060000002906", "00100000060000002904", // no active measurement
		"001000000800000002000100aa", "00100000080000002b000000", // wrong state/zero STOP payload
		"001000000e000000c0080000000000000000", // missing metrics
	} {
		var a autoDetect
		if _, err := a.handle(unhex(request), time.Time{}); err == nil {
			t.Fatalf("accepted malformed request %s", request)
		}
	}
	var a autoDetect
	a.handle(unhex("00100000060000001410"), time.Time{})
	if _, err := a.handle(unhex("00100000060000002904"), time.Time{}); err == nil {
		t.Fatal("accepted mismatched STOP")
	}
}

func FuzzAutoDetect(f *testing.F) {
	f.Add(unhex("00100000060034120100"))
	f.Add(unhex("00100000080004002b000200ddee"))
	f.Add(unhex("0010000012000300c00806000000d007000008000000"))
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, start := range []uint16{0x14, 0x1014} {
			var a autoDetect
			wire := unhex("00100000060000001400")
			binary.LittleEndian.PutUint16(wire[8:], start)
			a.handle(wire, time.Time{})
			a.handle(b, time.Time{}.Add(time.Second))
		}
	})
}

func BenchmarkAutoDetectRTT(b *testing.B) {
	var a autoDetect
	request := unhex("00100000060034120100")
	now := time.Unix(1234, 0)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := a.handle(request, now); err != nil {
			b.Fatal(err)
		}
	}
}
