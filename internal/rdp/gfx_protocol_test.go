package rdp

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func TestGFX81And80CapabilitiesGolden(t *testing.T) {
	for _, avc := range []bool{false, true} {
		wire := appendGFXCapabilities(nil, avc)
		want := unhex("12000000220000000200050108000400000002000000040008000400000002000000")
		if avc {
			want[18] = 0x12
		}
		if !bytes.Equal(wire, want) {
			t.Fatalf("GFX caps avc=%v: %x, want %x", avc, wire, want)
		}
		g := gfxNegotiation{avc: avc}
		if err := g.confirm(wire[10:22]); err != nil {
			t.Fatal(err)
		}
		if g.version != gfxVersion81 || g.flags&1 != 0 {
			t.Fatal("wrong GFX version/THINCLIENT")
		}
		for _, codec := range []uint16{0, 3, 8, 9, 0xa, 0xc} {
			if err := g.codecAllowed(codec); err != nil {
				t.Fatal(err)
			}
		}
		if err := g.codecAllowed(0xb); (err == nil) != avc {
			t.Fatal("AVC420 flag ignored")
		}
		for _, codec := range []uint16{0xe, 0xf, 0xb0, 0xff} {
			if err := g.codecAllowed(codec); err == nil || !strings.Contains(err.Error(), "unnegotiated") {
				t.Fatalf("accepted codec %#x", codec)
			}
		}
		if err := g.confirm(wire[10:22]); err == nil {
			t.Fatal("duplicate CAPS_CONFIRM accepted")
		}
		g = gfxNegotiation{avc: avc}
		if err := g.confirm(wire[22:]); err != nil {
			t.Fatal(err)
		}
		if err := g.codecAllowed(0xb); err == nil {
			t.Fatal("AVC420 allowed under 8.0")
		}
	}
}

func TestGFXRejectsMalformedHeadersVersionsAndFlags(t *testing.T) {
	wire := appendGFXCapabilities(nil, true)
	for n := 0; n < len(wire); n++ {
		if _, _, err := nextGFX(wire[:n]); err == nil {
			t.Fatalf("accepted truncated GFX PDU at %d", n)
		}
	}
	for _, at := range []int{2, 4} {
		bad := bytes.Clone(wire)
		bad[at]++
		if _, _, err := nextGFX(bad); err == nil {
			t.Fatal("accepted nonzero flags or bad length")
		}
	}
	for _, version := range []uint32{0x80000, 0xa0002, 0xa0100, 0xa0200, 0xa0701} {
		body := bytes.Clone(wire[10:22])
		binary.LittleEndian.PutUint32(body, version)
		g := gfxNegotiation{avc: true}
		if err := g.confirm(body); err == nil || !strings.Contains(err.Error(), "unadvertised") {
			t.Fatalf("accepted unadvertised version %#x", version)
		}
	}
	for _, flags := range []uint32{0, 1, 0x10, 0x13, 0x22} {
		body := bytes.Clone(wire[10:22])
		binary.LittleEndian.PutUint32(body[8:], flags)
		g := gfxNegotiation{avc: true}
		if err := g.confirm(body); err == nil {
			t.Fatalf("accepted changed flags %#x", flags)
		}
	}
	// Windows without H.264 enabled confirms 8.1 with only SMALL_CACHE.
	body := bytes.Clone(wire[10:22])
	binary.LittleEndian.PutUint32(body[8:], gfxSmallCache)
	noAVC := gfxNegotiation{avc: true}
	if err := noAVC.confirm(body); err != nil {
		t.Fatal(err)
	}
	if err := noAVC.codecAllowed(gfxCodecAVC420); err == nil {
		t.Fatal("AVC420 allowed after the server cleared it")
	}
	if err := noAVC.codecAllowed(gfxCodecPlanar); err != nil {
		t.Fatal(err)
	}
	var g gfxNegotiation
	if err := g.codecAllowed(0); err == nil {
		t.Fatal("graphics before capability negotiation")
	}
}

func FuzzGFXProtocol(f *testing.F) {
	f.Add(appendGFXCapabilities(nil, true))
	f.Add(unhex("1300000014000000050108000400000012000000"))
	f.Fuzz(func(t *testing.T, b []byte) {
		p, _, err := nextGFX(b)
		if err == nil && p.cmd == 0x13 {
			g := gfxNegotiation{avc: true}
			g.confirm(p.body)
		}
	})
}

func BenchmarkGFXProtocol(b *testing.B) {
	scratch := make([]byte, 0, 64)
	b.ReportAllocs()
	for b.Loop() {
		wire := appendGFXCapabilities(scratch[:0], true)
		p, _, err := nextGFX(wire)
		if err != nil || p.cmd != 0x12 {
			b.Fatal(err)
		}
	}
}
