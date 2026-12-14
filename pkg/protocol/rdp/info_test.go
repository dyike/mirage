package rdp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func TestClientInfoEnablesAudio(t *testing.T) {
	wire, err := clientInfo(Config{Username: "u", Audio: true}, netip.MustParseAddr("192.0.2.1"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if flags := binary.LittleEndian.Uint32(wire[8:]); flags&0x80000 != 0 || flags&0x2000 != 0 {
		t.Fatalf("audio flags %#x: playback must come to the client", flags)
	}
}

func TestClientInfoUnicodeLengthsAndExtendedInfo(t *testing.T) {
	le := binary.LittleEndian
	for _, address := range []string{"192.0.2.12", "2001:db8::1234", "fe80::1%en0", "::ffff:192.0.2.12"} {
		cfg := Config{Username: "用户😀", Domain: "DOMAIN", Password: "paßword"}
		ip := netip.MustParseAddr(address).Unmap().WithZone("")
		wire, err := clientInfo(cfg, netip.MustParseAddr(address), 8*3600)
		if err != nil {
			t.Fatal(err)
		}
		defer clear(wire)
		flags := le.Uint32(wire[8:])
		if le.Uint32(wire) != 0x40 || flags&0x18 != 0x18 || flags&0xe00 != 0 {
			t.Fatal("missing security/Unicode/autologon flags, or enabled bulk compression")
		}
		if flags&0x80000 == 0 || flags&0x2000 != 0 {
			t.Fatal("audio playback must be off unless requested, and never left on the server")
		}
		at := 22
		for i, text := range []string{cfg.Domain, cfg.Username, cfg.Password, "", ""} {
			n := int(le.Uint16(wire[12+2*i:]))
			if n != len(utf16LE(text)) || !bytes.Equal(wire[at:at+n], utf16LE(text)) ||
				wire[at+n] != 0 || wire[at+n+1] != 0 {
				t.Fatalf("invalid Unicode field %d", i)
			}
			at += n + 2
		}
		family := uint16(2)
		if ip.Is6() {
			family = 23
		}
		if le.Uint16(wire[at:]) != family {
			t.Fatal("wrong address family")
		}
		n := int(le.Uint16(wire[at+2:]))
		if !bytes.Equal(wire[at+4:at+4+n], append(utf16LE(ip.String()), 0, 0)) {
			t.Fatal("wrong client address")
		}
		at += 4 + n
		n = int(le.Uint16(wire[at:]))
		at += 2 + n
		if int32(le.Uint32(wire[at:])) != -480 || len(wire)-at != 182 || le.Uint32(wire[at+176:]) != 0x184 {
			t.Fatal("wrong timezone, extended length or performance flags")
		}
	}
	if _, err := clientInfo(Config{Username: strings.Repeat("😀", 127) + "a"}, netip.MustParseAddr("::1"), 0); err != nil {
		t.Fatal("255 UTF-16 code units must fit")
	}
	for _, text := range []string{"name\x00tail", string([]byte{0xff}), strings.Repeat("😀", 128), strings.Repeat("x", 256)} {
		if _, err := clientInfo(Config{Username: text}, netip.MustParseAddr("::1"), 0); err == nil {
			t.Fatal("accepted invalid or oversized credential")
		}
	}
	if _, err := clientInfo(Config{}, netip.Addr{}, 0); err == nil {
		t.Fatal("accepted invalid address")
	}
	wire, err := clientInfo(Config{}, netip.MustParseAddr("127.0.0.1"), 0)
	if err != nil || le.Uint32(wire[8:])&8 != 0 {
		t.Fatal("enabled autologon without a user")
	}
}

func TestValidClientLicensing(t *testing.T) {
	wire := unhex("80000000ff031000070000000200000004000000")
	if err := validClientLicense(wire); err != nil {
		t.Fatal(err)
	}
	withCapability := bytes.Clone(wire)
	withCapability[1] = 2    // actual xrdp 0.10.1 license header: 0x0280
	withCapability[2] = 0xff // flagsHi is ignored without SEC_FLAGSHI_VALID
	if err := validClientLicense(withCapability); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < len(wire); n++ {
		if err := validClientLicense(wire[:n]); err == nil {
			t.Fatalf("accepted truncated license at %d", n)
		}
	}
	for _, mutation := range []struct {
		at    int
		value byte
	}{
		{0, 0x88}, {5, 2}, {6, 15}, {8, 6}, {12, 1}, {16, 3}, {18, 1},
	} {
		bad := bytes.Clone(wire)
		bad[mutation.at] = mutation.value
		if err := validClientLicense(bad); err == nil {
			t.Fatalf("accepted malformed license at %d", mutation.at)
		}
	}
	bad := bytes.Clone(wire)
	bad[8] = 6
	var status *LicenseError
	if err := validClientLicense(bad); !errors.As(err, &status) || status.Code != 6 || !strings.Contains(err.Error(), "license server") {
		t.Fatalf("licensing failure = %v", err)
	}
	bad[4] = 1 // The status-only parser must not accept a LICENSE_REQUEST.
	if err := validClientLicense(bad); err == nil || !strings.Contains(err.Error(), "licensing status") {
		t.Fatal("status-only parser accepted LICENSE_REQUEST")
	}
}

func FuzzLicense(f *testing.F) {
	f.Add(unhex("80000000ff031000070000000200000004000000"))
	f.Fuzz(func(t *testing.T, b []byte) { validClientLicense(b) })
}
