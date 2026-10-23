package rdp

import (
	"bytes"
	"encoding/binary"
	"image"
	"testing"
)

// General and Bitmap blocks from MS-RDPBCGR 4.1.12, isolated in a minimal
// Demand Active body. These are receive vectors, not our own encoder output.
const demandGolden = "ea030100040038005244500002000000" +
	"01001800010003000002000000001d040000000000000101" +
	"02001c00180001000100010000050004000001000100000001000000" +
	"00000000"

func TestDemandActiveGolden(t *testing.T) {
	wire := unhex(demandGolden)
	demand, err := parseDemandActive(wire)
	if err != nil || demand.shareID != 0x103ea || demand.size != image.Pt(1280, 1024) || demand.depth != 24 ||
		!demand.fastOutput || !demand.refreshRect || !demand.suppressOutput {
		t.Fatalf("Demand Active = %+v, %v", demand, err)
	}
	for n := 0; n < len(wire); n++ {
		if _, err := parseDemandActive(wire[:n]); err == nil {
			t.Fatalf("accepted truncated Demand Active at %d", n)
		}
	}
	for _, mutation := range []struct {
		at    int
		value byte
	}{
		{4, 0xff}, {6, 0xff}, {12, 0xff}, {16, 2}, {18, 3}, {40, 1}, {44, 7}, {53, 0xff},
	} {
		bad := bytes.Clone(wire)
		bad[mutation.at] = mutation.value
		if _, err := parseDemandActive(bad); err == nil {
			t.Fatalf("accepted invalid capability at %d", mutation.at)
		}
	}
}

func TestConfirmActiveAdvertisesNoOrdersOrLegacyCompression(t *testing.T) {
	demand, err := parseDemandActive(unhex(demandGolden))
	if err != nil {
		t.Fatal(err)
	}
	wire := confirmActive(Config{KeyboardLayout: 0x407}, demand, 1007)
	share, rest, err := nextShare(wire)
	if err != nil || len(rest) != 0 || share.typ != 3 || share.source != 1007 {
		t.Fatalf("Confirm Active = %+v, %v", share, err)
	}
	le := binary.LittleEndian
	b := share.body
	if le.Uint32(b) != demand.shareID || le.Uint16(b[4:]) != 1002 || le.Uint16(b[6:]) != 6 ||
		!bytes.Equal(b[10:16], []byte("MIRAGE")) || int(le.Uint16(b[8:])) != len(b)-16 {
		t.Fatalf("wrong Confirm Active length or originator: %x", b[:20])
	}
	count := int(le.Uint16(b[16:]))
	r := wireReader{b: b[20:]}
	seen := map[uint16]bool{}
	for range count {
		header := r.take(4)
		if r.err != nil {
			t.Fatal(r.err)
		}
		typ, n := le.Uint16(header), int(le.Uint16(header[2:]))
		body := r.take(n - 4)
		if r.err != nil || seen[typ] {
			t.Fatal("invalid capability boundary or duplicate")
		}
		seen[typ] = true
		switch typ {
		case 1:
			if le.Uint16(body[8:]) != 0 || le.Uint16(body[10:]) != 0x405 {
				t.Fatal("general flags")
			}
		case 2:
			if le.Uint16(body) != 32 || le.Uint16(body[8:]) != 1280 || le.Uint16(body[10:]) != 1024 {
				t.Fatal("bitmap geometry")
			}
		case 3:
			if !bytes.Equal(body[32:64], make([]byte, 32)) {
				t.Fatal("advertised unimplemented GDI orders")
			}
			if le.Uint16(body[30:])&0x0a != 0x0a {
				t.Fatal("order flags miss mandatory NEGOTIATEORDERSUPPORT/ZEROBOUNDSDELTASSUPPORT")
			}
		case 16:
			for i := 0; i < 10; i++ {
				cell := le.Uint16(body[i*4+2:])
				if le.Uint16(body[i*4:]) == 0 || cell < 4 || cell > 2048 || cell&(cell-1) != 0 {
					t.Fatal("glyph cache cell size must be a power of two in 4..2048")
				}
			}
			if le.Uint16(body[44:]) != 0 {
				t.Fatal("advertised glyph orders")
			}
		case 13:
			if le.Uint16(body) != 0x13d || le.Uint32(body[4:]) != 0x407 {
				t.Fatal("input flags or keyboard layout")
			}
		case 20:
			if le.Uint32(body) != 0 || le.Uint32(body[4:]) != 1600 {
				t.Fatal("channel compression or chunk size")
			}
		case 28, 29:
			t.Fatal("advertised unimplemented classic surface/bitmap codecs")
		}
	}
	if r.err != nil || len(r.b) != 0 || !seen[1] || !seen[2] || !seen[13] {
		t.Fatal("incomplete capabilities")
	}
}

func FuzzDemandActive(f *testing.F) {
	f.Add(unhex(demandGolden))
	f.Fuzz(func(t *testing.T, data []byte) { parseDemandActive(data) })
}
