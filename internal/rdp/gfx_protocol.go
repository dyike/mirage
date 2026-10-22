package rdp

import (
	"encoding/binary"
	"fmt"
)

const (
	gfxVersion8   uint32 = 0x80004
	gfxVersion81  uint32 = 0x80105
	gfxVersion10  uint32 = 0xa0002
	gfxVersion102 uint32 = 0xa0200
	gfxVersion104 uint32 = 0xa0400
	gfxVersion107 uint32 = 0xa0701

	gfxSmallCache       uint32 = 2
	gfxAVC420           uint32 = 0x10 // 8.1: AVC420 supported
	gfxAVCDisabled      uint32 = 0x20 // 10.x: no AVC at all
	gfxScaledMapDisable uint32 = 0x80 // 10.7: no MapSurfaceToScaledOutput
)

// gfxCapSets is what the client advertises, oldest first. Windows 11 only
// sends H.264 to 10.x clients: with 8.1 alone it confirms AVC420 cleared
// and encodes even video with ClearCodec and Progressive.
func gfxCapSets(avc bool) [6][2]uint32 {
	flags81, flags10 := gfxSmallCache, gfxSmallCache
	if avc {
		flags81 |= gfxAVC420
	} else {
		flags10 |= gfxAVCDisabled
	}
	return [6][2]uint32{{gfxVersion8, gfxSmallCache}, {gfxVersion81, flags81}, {gfxVersion10, flags10},
		{gfxVersion102, flags10}, {gfxVersion104, flags10}, {gfxVersion107, flags10 | gfxScaledMapDisable}}
}

const (
	gfxCodecRaw         uint16 = 0
	gfxCodecRemoteFX    uint16 = 3
	gfxCodecClear       uint16 = 8
	gfxCodecProgressive uint16 = 9
	gfxCodecPlanar      uint16 = 0xa
	gfxCodecAVC420      uint16 = 0xb
	gfxCodecAlpha       uint16 = 0xc
	gfxCodecAVC444      uint16 = 0xe
	gfxCodecAVC444v2    uint16 = 0xf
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

const gfxCapsSize = 8 + 2 + 6*12

func appendGFXCapabilities(dst []byte, avc bool) []byte {
	sets := gfxCapSets(avc)
	dst = appendGFXHeader(dst, 0x12, gfxCapsSize)
	dst = binary.LittleEndian.AppendUint16(dst, uint16(len(sets)))
	for _, c := range sets {
		dst = binary.LittleEndian.AppendUint32(dst, c[0])
		dst = binary.LittleEndian.AppendUint32(dst, 4)
		dst = binary.LittleEndian.AppendUint32(dst, c[1])
	}
	return dst
}

type gfxNegotiation struct {
	avc            bool // advertised only when native decode is available and enabled
	version, flags uint32
	avc420         bool // the confirmed capability set permits AVC420
}

func (g *gfxNegotiation) confirm(body []byte) error {
	if g.version != 0 || len(body) != 12 || binary.LittleEndian.Uint32(body[4:]) != 4 {
		return errGFX
	}
	version, flags := binary.LittleEndian.Uint32(body), binary.LittleEndian.Uint32(body[8:])
	advertised, found := uint32(0), false
	for _, c := range gfxCapSets(g.avc) {
		if c[0] == version {
			advertised, found = c[1], true
		}
	}
	if !found {
		return &ProtocolError{fmt.Sprintf("server selected unadvertised RDPGFX version %#x", version)}
	}
	// A server without H.264 confirms AVC off: AVC420 cleared on 8.1, or
	// AVC_DISABLED set on 10.x. It may not enable AVC or change other flags.
	const avcBits = gfxAVC420 | gfxAVCDisabled
	valid := flags&^avcBits == advertised&^avcBits
	switch version {
	case gfxVersion8:
		valid = valid && flags&avcBits == 0
	case gfxVersion81:
		valid = valid && flags&gfxAVCDisabled == 0 && flags&^advertised == 0
	default:
		valid = valid && flags&gfxAVC420 == 0 && (flags&gfxAVCDisabled != 0 || advertised&gfxAVCDisabled == 0)
	}
	if !valid {
		return &ProtocolError{"server changed the advertised RDPGFX capability flags"}
	}
	g.version, g.flags = version, flags
	switch version {
	case gfxVersion8:
	case gfxVersion81:
		g.avc420 = flags&gfxAVC420 != 0
	default:
		g.avc420 = g.avc && flags&gfxAVCDisabled == 0
	}
	return nil
}

func (g *gfxNegotiation) codecAllowed(codec uint16) error {
	if g.version == 0 {
		return &ProtocolError{"graphics received before CAPS_CONFIRM"}
	}
	switch codec {
	case gfxCodecRaw, gfxCodecRemoteFX, gfxCodecClear, gfxCodecProgressive, gfxCodecPlanar, gfxCodecAlpha:
		return nil
	case gfxCodecAVC420:
		if g.avc420 {
			return nil
		}
	case gfxCodecAVC444, gfxCodecAVC444v2:
		// Windows sends these only when its "Prioritize H.264/AVC 444"
		// policy is enabled; by default 10.x clients get AVC420.
		return &ProtocolError{"server sent H.264 AVC444, which this client does not decode yet; disable the server's AVC444 policy"}
	}
	return &ProtocolError{fmt.Sprintf("server sent unnegotiated graphics codec %#x", codec)}
}
