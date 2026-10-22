package rdp

import (
	"encoding/binary"
	"fmt"
)

const (
	gfxVersion8   uint32 = 0x80004
	gfxVersion81  uint32 = 0x80105
	gfxSmallCache uint32 = 2
	gfxAVC420     uint32 = 0x10
)

const (
	gfxCodecRaw         uint16 = 0
	gfxCodecRemoteFX    uint16 = 3
	gfxCodecClear       uint16 = 8
	gfxCodecProgressive uint16 = 9
	gfxCodecPlanar      uint16 = 0xa
	gfxCodecAVC420      uint16 = 0xb
	gfxCodecAlpha       uint16 = 0xc
)

var errGFX = &ProtocolError{"invalid graphics pipeline PDU"}

type gfxPDU struct {
	cmd  uint16
	body []byte
}

func nextGFX(data []byte) (gfxPDU, []byte, error) {
	if len(data) < 8 {
		return gfxPDU{}, nil, errGFX
	}
	le := binary.LittleEndian
	n := uint64(le.Uint32(data[4:]))
	if n < 8 || n > uint64(len(data)) || le.Uint16(data[2:]) != 0 {
		return gfxPDU{}, nil, errGFX
	}
	return gfxPDU{le.Uint16(data), data[8:int(n)]}, data[int(n):], nil
}

func appendGFXHeader(dst []byte, cmd uint16, size uint32) []byte {
	dst = binary.LittleEndian.AppendUint16(dst, cmd)
	dst = append(dst, 0, 0)
	return binary.LittleEndian.AppendUint32(dst, size)
}

func appendGFXCapabilities(dst []byte, avc bool) []byte {
	dst = appendGFXHeader(dst, 0x12, 34)
	dst = binary.LittleEndian.AppendUint16(dst, 2)
	flags := gfxSmallCache
	if avc {
		flags |= gfxAVC420
	}
	for _, c := range [2]struct{ version, flags uint32 }{{gfxVersion81, flags}, {gfxVersion8, gfxSmallCache}} {
		dst = binary.LittleEndian.AppendUint32(dst, c.version)
		dst = binary.LittleEndian.AppendUint32(dst, 4)
		dst = binary.LittleEndian.AppendUint32(dst, c.flags)
	}
	return dst
}

type gfxNegotiation struct {
	avc            bool // advertised only when native decode is available and enabled
	version, flags uint32
}

func (g *gfxNegotiation) confirm(body []byte) error {
	if g.version != 0 || len(body) != 12 || binary.LittleEndian.Uint32(body[4:]) != 4 {
		return errGFX
	}
	version, flags := binary.LittleEndian.Uint32(body), binary.LittleEndian.Uint32(body[8:])
	if version != gfxVersion8 && version != gfxVersion81 {
		return &ProtocolError{fmt.Sprintf("server selected unadvertised RDPGFX version %#x (only 8.0/8.1 supported)", version)}
	}
	// A server without H.264 enabled confirms 8.1 with AVC420 cleared;
	// codecAllowed then rejects AVC420 surfaces. No other change is allowed.
	if flags&^gfxAVC420 != gfxSmallCache || (flags&gfxAVC420 != 0 && (version != gfxVersion81 || !g.avc)) {
		return &ProtocolError{"server changed the advertised RDPGFX capability flags"}
	}
	g.version, g.flags = version, flags
	return nil
}

func (g *gfxNegotiation) codecAllowed(codec uint16) error {
	if g.version == 0 {
		return &ProtocolError{"graphics received before CAPS_CONFIRM"}
	}
	switch codec {
	case gfxCodecRaw, gfxCodecRemoteFX, gfxCodecClear, gfxCodecProgressive, gfxCodecPlanar, gfxCodecAlpha:
		return nil
	case gfxCodecAVC420: // AVC420 requires 8.1 and the explicit flag
		if g.version == gfxVersion81 && g.flags&gfxAVC420 != 0 {
			return nil
		}
	}
	return &ProtocolError{fmt.Sprintf("server sent unnegotiated graphics codec %#x", codec)}
}
