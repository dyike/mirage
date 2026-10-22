package rdp

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
)

// gfxConfirmBody is the CAPS_CONFIRM body for advertised capability set i.
func gfxConfirmBody(wire []byte, i int) []byte { return bytes.Clone(wire[10+12*i : 22+12*i]) }

func TestGFXCapabilitiesGolden(t *testing.T) {
	want := "12000000520000000600" +
		"04000800" + "04000000" + "02000000" + // 8.0: SMALL_CACHE
		"05010800" + "04000000" + "%02x000000" + // 8.1: SMALL_CACHE, AVC420 when enabled
		"02000a00" + "04000000" + "%02x000000" + // 10.0, 10.2, 10.4: AVC_DISABLED unless enabled
		"00020a00" + "04000000" + "%02x000000" +
		"00040a00" + "04000000" + "%02x000000" +
		"01070a00" + "04000000" + "%02x000000" // 10.7 adds SCALEDMAP_DISABLE
	for _, avc := range []bool{false, true} {
		f81, f10 := 0x02, 0x22
		if avc {
			f81, f10 = 0x12, 0x02
		}
		wire := appendGFXCapabilities(nil, avc)
		if exp := unhex(fmt.Sprintf(want, f81, f10, f10, f10, f10|0x80)); !bytes.Equal(wire, exp) {
			t.Fatalf("GFX caps avc=%v: %x, want %x", avc, wire, exp)
		}
		for i, set := range gfxCapSets(avc) {
			g := gfxNegotiation{avc: avc}
			if err := g.confirm(gfxConfirmBody(wire, i)); err != nil || g.version != set[0] {
				t.Fatalf("confirm %#x: %v", set[0], err)
			}
			for _, codec := range []uint16{0, 3, 8, 9, 0xa, 0xc} {
				if err := g.codecAllowed(codec); err != nil {
					t.Fatal(err)
				}
			}
			if err := g.codecAllowed(gfxCodecAVC420); (err == nil) != (avc && i > 0) {
				t.Fatalf("AVC420 under %#x avc=%v: %v", set[0], avc, err)
			}
			for _, codec := range []uint16{gfxCodecAVC444, gfxCodecAVC444v2} {
				if err := g.codecAllowed(codec); err == nil || !strings.Contains(err.Error(), "AVC444") {
					t.Fatalf("AVC444 codec %#x: %v", codec, err)
				}
			}
			for _, codec := range []uint16{0xb0, 0xff} {
				if err := g.codecAllowed(codec); err == nil || !strings.Contains(err.Error(), "unnegotiated") {
					t.Fatalf("accepted codec %#x", codec)
				}
			}
			if err := g.confirm(gfxConfirmBody(wire, i)); err == nil {
				t.Fatal("duplicate CAPS_CONFIRM accepted")
			}
		}
	}
}

// A server without H.264 turns AVC off, which the client then honours.
func TestGFXServerDisablesAVC(t *testing.T) {
	wire := appendGFXCapabilities(nil, true)
	for i, flags := range map[int]uint32{1: gfxSmallCache, 2: gfxSmallCache | gfxAVCDisabled, 5: gfxSmallCache | gfxScaledMapDisable | gfxAVCDisabled} {
		body := gfxConfirmBody(wire, i)
		binary.LittleEndian.PutUint32(body[8:], flags)
		g := gfxNegotiation{avc: true}
		if err := g.confirm(body); err != nil {
			t.Fatal(err)
		}
		if g.codecAllowed(gfxCodecAVC420) == nil || g.codecAllowed(gfxCodecPlanar) != nil {
			t.Fatalf("set %d with flags %#x", i, flags)
		}
	}
	// The server may not enable AVC that the client disabled.
	off := appendGFXCapabilities(nil, false)
	body := gfxConfirmBody(off, 5)
	binary.LittleEndian.PutUint32(body[8:], gfxSmallCache|gfxScaledMapDisable)
	if err := (&gfxNegotiation{}).confirm(body); err == nil {
		t.Fatal("server enabled disabled AVC")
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
	for _, version := range []uint32{0x80000, 0xa0100, 0xa0301, 0xa0502, 0xa0600} {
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
