package rdp

import (
	"encoding/binary"
	"math"
	"time"
)

var errAutoDetect = &ProtocolError{"invalid TCP network auto-detect request"}

// autoDetect belongs to the single protocol reader. Only the immediate
// response is written; it is never retained across the next handle call.
type autoDetect struct {
	active, connectTime bool
	started             time.Time
	bytes               uint32
	baseRTT, averageRTT uint32 // milliseconds, as reported by the server
	bandwidth           uint32 // kilobits/second, as reported by the server
	response            [18]byte
}

func (a *autoDetect) addBytes(n uint64) {
	if n >= uint64(math.MaxUint32-a.bytes) {
		a.bytes = math.MaxUint32
	} else {
		a.bytes += uint32(n)
	}
}

// received accounts for ordinary data between a post-connect START/STOP.
// Call with bytes after any RDP security header, once per received PDU.
// Connect-time measurements count only BW_PAYLOAD and BW_STOP instead.
func (a *autoDetect) received(n int) {
	if a.active && !a.connectTime && n > 0 {
		a.addBytes(uint64(n))
	}
}

func (a *autoDetect) reply(sequence uint16, typ uint16, n int) []byte {
	b := a.response[:4+n]
	clear(b)
	binary.LittleEndian.PutUint16(b, 0x2000) // SEC_AUTODETECT_RSP
	b[4], b[5] = byte(n), 1
	binary.LittleEndian.PutUint16(b[6:], sequence)
	binary.LittleEndian.PutUint16(b[8:], typ)
	return b
}

func (a *autoDetect) handle(data []byte, now time.Time) ([]byte, error) {
	// Auto-detect always carries a Basic Security Header under TLS. Reject
	// double encryption and UDP/multitransport messages we never negotiated.
	if len(data) < 10 || binary.LittleEndian.Uint16(data) != 0x1000 || binary.LittleEndian.Uint16(data[2:]) != 0 {
		return nil, errAutoDetect
	}
	b := data[4:]
	if b[1] != 0 || int(b[0]) > len(b) {
		return nil, errAutoDetect
	}
	sequence, typ := binary.LittleEndian.Uint16(b[2:]), binary.LittleEndian.Uint16(b[4:])
	switch typ {
	case 0x0001, 0x1001: // immediate RTT response
		if b[0] != 6 || len(b) != 6 {
			return nil, errAutoDetect
		}
		a.received(len(b))
		return a.reply(sequence, 0, 6), nil
	case 0x0014, 0x1014:
		if b[0] != 6 || len(b) != 6 {
			return nil, errAutoDetect
		}
		// A second START resets an in-progress measurement (3.2.5.14).
		a.active, a.connectTime, a.started, a.bytes = true, typ == 0x1014, now, 0
		return nil, nil
	case 0x0002:
		if !a.active || !a.connectTime || b[0] != 8 || len(b) < 8 || int(binary.LittleEndian.Uint16(b[6:])) != len(b)-8 {
			return nil, errAutoDetect
		}
		// 3.2.5.14 explicitly includes the 8-byte auto-detect header.
		a.addBytes(uint64(len(b)))
		return nil, nil
	case 0x002b, 0x0429:
		if !a.active || a.connectTime != (typ == 0x002b) {
			return nil, errAutoDetect
		}
		if a.connectTime {
			if b[0] != 8 || len(b) <= 8 || int(binary.LittleEndian.Uint16(b[6:])) != len(b)-8 {
				return nil, errAutoDetect
			}
			a.addBytes(uint64(len(b)))
		} else if b[0] != 6 || len(b) != 6 {
			return nil, errAutoDetect
		}
		delta := now.Sub(a.started).Milliseconds()
		if delta < 0 {
			return nil, errAutoDetect
		}
		if delta > math.MaxUint32 {
			delta = math.MaxUint32
		}
		responseType := uint16(0x000b)
		if a.connectTime {
			responseType = 3
		}
		a.active = false
		response := a.reply(sequence, responseType, 14)
		binary.LittleEndian.PutUint32(response[10:], uint32(delta))
		binary.LittleEndian.PutUint32(response[14:], a.bytes)
		return response, nil
	case 0x0840, 0x0880, 0x08c0:
		n := 14
		if typ == 0x08c0 {
			n = 18
		}
		if int(b[0]) != n || len(b) != n {
			return nil, errAutoDetect
		}
		a.received(len(b))
		if typ&0x40 != 0 {
			a.baseRTT = binary.LittleEndian.Uint32(b[6:])
		}
		if typ&0x80 != 0 {
			at := 6
			if typ == 0x08c0 {
				at = 10
			}
			a.bandwidth = binary.LittleEndian.Uint32(b[at:])
		}
		a.averageRTT = binary.LittleEndian.Uint32(b[n-4:])
		return nil, nil
	default:
		return nil, errAutoDetect
	}
}
