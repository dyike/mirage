package rdp

import (
	"encoding/binary"
	"image"
	"runtime"
)

var errCapabilities = &ProtocolError{"invalid Demand Active capabilities"}

type demandActive struct {
	shareID        uint32
	size           image.Point
	depth          uint16
	inputFlags     uint16
	fastOutput     bool
	refreshRect    bool
	suppressOutput bool
}

func parseDemandActive(body []byte) (demandActive, error) {
	if len(body) < 16 {
		return demandActive{}, errCapabilities
	}
	le := binary.LittleEndian
	descriptor, combined := int(le.Uint16(body[4:])), int(le.Uint16(body[6:]))
	if combined < 4 || 8+descriptor+combined+4 != len(body) {
		return demandActive{}, errCapabilities
	}
	r := wireReader{b: body[8+descriptor : 8+descriptor+combined]}
	header := r.take(4)
	count := int(le.Uint16(header))
	if count > 64 || count*4 > len(r.b) {
		return demandActive{}, errCapabilities
	}
	var seen uint64
	result := demandActive{shareID: le.Uint32(body)}
	for range count {
		header := r.take(4)
		if r.err != nil {
			return demandActive{}, errCapabilities
		}
		typ, n := le.Uint16(header), int(le.Uint16(header[2:]))
		if n < 4 || (typ < 64 && seen&(uint64(1)<<typ) != 0) {
			return demandActive{}, errCapabilities
		}
		if typ < 64 {
			seen |= uint64(1) << typ
		}
		b := r.take(n - 4)
		if r.err != nil {
			return demandActive{}, errCapabilities
		}
		switch typ {
		case 1: // General
			if len(b) != 20 || le.Uint16(b[4:]) != 0x200 {
				return demandActive{}, errCapabilities
			}
			result.fastOutput = le.Uint16(b[10:])&1 != 0
			result.refreshRect, result.suppressOutput = b[18] != 0, b[19] != 0
		case 2: // Bitmap
			if len(b) != 24 {
				return demandActive{}, errCapabilities
			}
			result.depth = le.Uint16(b)
			if result.depth != 8 && result.depth != 15 && result.depth != 16 && result.depth != 24 && result.depth != 32 {
				return demandActive{}, errCapabilities
			}
			result.size = image.Pt(int(le.Uint16(b[8:])), int(le.Uint16(b[10:])))
			if _, err := initialSize(Config{DesktopSize: result.size}); err != nil || result.size == (image.Point{}) {
				return demandActive{}, errCapabilities
			}
		case 13: // Input
			if len(b) != 84 {
				return demandActive{}, errCapabilities
			}
			result.inputFlags = le.Uint16(b)
		}
	}
	if r.err != nil || len(r.b) != 0 || seen&6 != 6 { // General + Bitmap
		return demandActive{}, errCapabilities
	}
	return result, nil
}

func capability(dst []byte, typ uint16, size int) ([]byte, []byte) {
	start := len(dst)
	dst = binary.LittleEndian.AppendUint16(dst, typ)
	dst = binary.LittleEndian.AppendUint16(dst, uint16(size))
	dst = append(dst, make([]byte, size-4)...)
	return dst, dst[start+4:]
}

// clientCapabilities negotiates the RDP base protocol. GFX codecs/versions
// are negotiated separately on the Microsoft::Windows::RDS::Graphics DVC.
// This handshake remains internal until all advertised update paths exist.
func clientCapabilities(cfg Config, demand demandActive, user uint16) ([]byte, uint16) {
	le := binary.LittleEndian
	dst := make([]byte, 0, 512)
	var b []byte
	var count uint16
	add := func(typ uint16, n int) {
		dst, b = capability(dst, typ, n)
		count++
	}
	add(1, 24)
	platform := uint16(4) // UNIX
	switch runtime.GOOS {
	case "darwin":
		platform = 6
	case "ios":
		platform = 5
	case "windows":
		platform = 1
	}
	le.PutUint16(b, platform)
	le.PutUint16(b[4:], 0x200)
	le.PutUint16(b[10:], 0x405) // fast-path output, long credentials, no bitmap header
	add(2, 28)
	le.PutUint16(b, 32)
	for _, at := range []int{2, 4, 6, 14, 16, 20} {
		le.PutUint16(b[at:], 1)
	}
	le.PutUint16(b[8:], uint16(demand.size.X))
	le.PutUint16(b[10:], uint16(demand.size.Y))
	b[19] = 8  // skip alpha; no lossy color reduction/subsampling
	add(3, 88) // disable all primary orders; use bitmap/GFX updates
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], 20)
	le.PutUint16(b[26:], 1)
	le.PutUint16(b[30:], 0x2a) // NEGOTIATEORDERSUPPORT | ZEROBOUNDSDELTASSUPPORT (both MUST) | COLORINDEXSUPPORT
	add(4, 40)                 // no classic bitmap cache cells
	add(5, 12)
	le.PutUint16(b[4:], 2)
	le.PutUint16(b[6:], 2)
	add(7, 12) // no activation shortcuts
	add(8, 10)
	le.PutUint16(b, 1)
	le.PutUint16(b[2:], 25)
	le.PutUint16(b[4:], 25)
	add(9, 8)
	le.PutUint16(b, user)
	add(10, 8)
	le.PutUint16(b, 6)
	add(12, 8) // system beeps disabled
	add(13, 88)
	le.PutUint16(b, 0x13d) // scan, mouseX, Unicode, fast-path input 1/2, horizontal wheel
	layout := cfg.KeyboardLayout
	if layout == 0 {
		layout = 0x409
	}
	le.PutUint32(b[4:], layout)
	le.PutUint32(b[8:], 4)
	le.PutUint32(b[16:], 12)
	add(14, 8)
	le.PutUint16(b, 1) // Font List supported; no glyph rendering orders
	add(15, 8)         // no cached brushes
	add(16, 52)        // GLYPH_SUPPORT_NONE; Windows still validates cache geometry
	for i, cell := range []uint16{4, 4, 8, 8, 16, 32, 64, 128, 256, 2048} {
		entries := uint16(254)
		if cell == 2048 {
			entries = 64
		}
		le.PutUint16(b[i*4:], entries)
		le.PutUint16(b[i*4+2:], cell)
	}
	le.PutUint32(b[40:], 256<<16|256) // fragment cache: 256 entries of 256 bytes
	add(20, 12)
	le.PutUint32(b[4:], 1600) // virtual channel chunks, no MPPC
	add(26, 8)
	le.PutUint32(b, 16<<20) // bounded fast-path fragment reassembly
	return dst, count
}

func confirmActive(cfg Config, demand demandActive, user uint16) []byte {
	caps, count := clientCapabilities(cfg, demand, user)
	body := binary.LittleEndian.AppendUint32(nil, demand.shareID)
	body = binary.LittleEndian.AppendUint16(body, 1002) // originator MUST be server channel ID
	body = binary.LittleEndian.AppendUint16(body, 6)
	body = binary.LittleEndian.AppendUint16(body, uint16(4+len(caps)))
	body = append(body, "MIRAGE"...)
	body = binary.LittleEndian.AppendUint16(body, count)
	body = append(body, 0, 0)
	body = append(body, caps...)
	return appendShareControl(nil, 3, user, body)
}
