package rdp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"unicode/utf8"
)

// clientInfo is emitted only after explicit certificate trust and optional
// NLA. Its plaintext must never enter Trace/Record and must be cleared by
// the caller immediately after writing it to the TLS connection.
func clientInfo(cfg Config, address netip.Addr, utcOffset int) ([]byte, error) {
	fields := [5][]byte{}
	defer func() {
		for _, field := range fields {
			clear(field)
		}
	}()
	for i, s := range []string{cfg.Domain, cfg.Username, cfg.Password, "", ""} {
		if len(s) > 1020 || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return nil, errors.New("rdp: invalid or oversized Client Info credential field")
		}
		fields[i] = utf16LE(s)
		if len(fields[i]) > 510 {
			return nil, errors.New("rdp: Client Info credential field exceeds 255 UTF-16 code units")
		}
	}
	if !address.IsValid() || utcOffset < -24*60*60 || utcOffset > 24*60*60 {
		return nil, errors.New("rdp: invalid client address or UTC offset")
	}
	address = address.Unmap().WithZone("")
	addr := utf16LE(address.String())
	if len(addr)+2 > 80 {
		return nil, errors.New("rdp: client address exceeds Extended Info limit")
	}
	le := binary.LittleEndian
	packet := make([]byte, 22, 512)
	le.PutUint16(packet, 0x40) // mandatory SEC_INFO_PKT Basic Security Header
	// INFO_UNICODE makes CodePage unused; keep it zero.
	flags := uint32(1 | 2 | 0x10 | 0x20 | 0x40 | 0x100 | 0x10000 | 0x20000)
	if !cfg.Audio {
		flags |= 0x80000 // INFO_NOAUDIOPLAYBACK: Windows then sends no audio at all
	}
	if cfg.Username != "" {
		flags |= 8 // INFO_AUTOLOGON
	}
	le.PutUint32(packet[8:], flags)
	for i, field := range fields {
		le.PutUint16(packet[12+2*i:], uint16(len(field)))
		packet = append(packet, field...)
		packet = append(packet, 0, 0)
	}
	family := uint16(2)
	if address.Is6() {
		family = 23
	}
	packet = le.AppendUint16(packet, family)
	packet = le.AppendUint16(packet, uint16(len(addr)+2))
	packet = append(packet, addr...)
	packet = append(packet, 0, 0)
	dir := utf16LE("/Mirage")
	packet = le.AppendUint16(packet, uint16(len(dir)+2))
	packet = append(packet, dir...)
	packet = append(packet, 0, 0)
	// Fixed offset timezone. A zero SYSTEMTIME month disables DST transitions;
	// do not invent Windows timezone identifiers for a local IANA timezone.
	var zone [172]byte
	le.PutUint32(zone[:], uint32(int32(-utcOffset/60)))
	copy(zone[4:68], utf16LE("Local"))
	packet = append(packet, zone[:]...)
	packet = le.AppendUint32(packet, 0)     // clientSessionId
	packet = le.AppendUint32(packet, 0x184) // fonts/composition/wallpaper on, menu animation off
	packet = le.AppendUint16(packet, 0)     // no auto-reconnect cookie
	return packet, nil
}

type LicenseError struct{ Code, Transition uint32 }

func (e *LicenseError) Error() string {
	return fmt.Sprintf("rdp: server licensing failed (%s, code=%#x transition=%#x)", licenseCode(e.Code), e.Code, e.Transition)
}

func licenseCode(code uint32) string {
	switch code {
	case 2:
		return "no license"
	case 3:
		return "invalid MAC"
	case 4:
		return "invalid scope"
	case 6:
		return "no license server"
	case 8:
		return "invalid client"
	case 0xb:
		return "invalid product ID"
	case 0xc:
		return "invalid message length"
	default:
		return "unrecognized status"
	}
}

// validClientLicense handles the terminal licensing message used by
// Windows workstation RDP and xrdp. Full RDS licensing (MS-RDPELE) is a
// separate handshake; reject it explicitly instead of pretending success.
func validClientLicense(data []byte) error {
	le := binary.LittleEndian
	// LICENSE_ENCRYPT_CS advertises a server capability, not encryption of
	// this packet. RESET/IGNORE_SEQNO and flagsHi (without FLAGSHI_VALID)
	// must be ignored. TLS still forbids SEC_ENCRYPT / double encryption.
	if len(data) < 8 || le.Uint16(data)&0x80 == 0 || le.Uint16(data)&^uint16(0x2b0) != 0 {
		return &ProtocolError{"invalid licensing security header"}
	}
	b := data[4:]
	if b[1]&15 != 3 || int(le.Uint16(b[2:])) != len(b) {
		return &ProtocolError{"invalid licensing preamble"}
	}
	if b[0] != 0xff {
		return &ProtocolError{"expected a licensing status message"}
	}
	if len(b) < 16 || int(le.Uint16(b[14:])) != len(b)-16 {
		return &ProtocolError{"invalid licensing status BLOB"}
	}
	code, transition := le.Uint32(b[4:]), le.Uint32(b[8:])
	if code == 7 && transition == 2 && len(b) == 16 && le.Uint16(b[12:]) == 4 {
		return nil
	}
	return &LicenseError{code, transition}
}
