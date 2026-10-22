package rdp

import (
	"bytes"
	"encoding/binary"
	"sync"
)

const gfxChannelName = "Microsoft::Windows::RDS::Graphics"

const (
	dvcCapabilities byte = iota + 1
	dvcOpened
	dvcMessage
	dvcClosed
)

var errDVC = &ProtocolError{"invalid dynamic virtual channel PDU or sequence"}

type dvcEvent struct {
	kind           byte
	id             uint32
	data, response []byte
}

// dvcManager has one reader owner. Phase 1 accepts only the graphics
// listener. Version 2 deliberately avoids an extra RDP8-Lite compression
// layer around GFX's already required ZGFX compression.
type dvcManager struct {
	version    uint16
	open       bool
	id         uint32
	limit      int
	total      uint32
	assembling bool
	buf        []byte
	control    [9]byte
}

func readDVCInteger(r *wireReader, width byte) uint32 {
	switch width {
	case 0:
		return uint32(r.u8())
	case 1:
		p := r.take(2)
		if p != nil {
			return uint32(binary.LittleEndian.Uint16(p))
		}
	case 2:
		p := r.take(4)
		if p != nil {
			return binary.LittleEndian.Uint32(p)
		}
	default:
		r.err = errDVC
	}
	return 0
}

func dvcIntegerWidth(n uint32) byte {
	if n <= 255 {
		return 0
	}
	if n <= 65535 {
		return 1
	}
	return 2
}

func appendDVCInteger(dst []byte, n uint32, width byte) []byte {
	switch width {
	case 0:
		return append(dst, byte(n))
	case 1:
		return binary.LittleEndian.AppendUint16(dst, uint16(n))
	default:
		return binary.LittleEndian.AppendUint32(dst, n)
	}
}

// The caller writes event.response before handling event.kind (notably
// before sending GFX CAPS_ADVERTISE after a successful CREATE response).
// Both response and data expire on the next accept call.
func (d *dvcManager) accept(data []byte) (dvcEvent, error) {
	if len(data) == 0 || len(data) > 1600 {
		return dvcEvent{}, errDVC
	}
	header := data[0]
	cmd, idWidth := header>>4, header&3
	if cmd == 5 {
		if d.version != 0 || idWidth != 0 || len(data) < 4 || data[1] != 0 {
			return dvcEvent{}, errDVC
		}
		version := binary.LittleEndian.Uint16(data[2:])
		if version < 1 || version > 3 || (version == 1 && len(data) != 4) || (version > 1 && len(data) != 12) {
			return dvcEvent{}, errDVC
		}
		d.version = min(version, 2)
		b := d.control[:4]
		b[0], b[1] = 0x50, 0
		binary.LittleEndian.PutUint16(b[2:], d.version)
		return dvcEvent{kind: dvcCapabilities, response: b}, nil
	}
	if d.version == 0 {
		return dvcEvent{}, errDVC
	}
	r := wireReader{b: data[1:]}
	id := readDVCInteger(&r, idWidth)
	if r.err != nil {
		return dvcEvent{}, errDVC
	}
	switch cmd {
	case 1:
		name := r.b
		if len(name) < 2 || name[len(name)-1] != 0 || bytes.IndexByte(name[:len(name)-1], 0) >= 0 || d.open && id == d.id {
			return dvcEvent{}, errDVC
		}
		status := uint32(0x80004002) // E_NOINTERFACE: unsupported listener
		kind := byte(0)
		if bytes.Equal(name[:len(name)-1], []byte(gfxChannelName)) && !d.open {
			if d.limit <= 0 {
				return dvcEvent{}, errDVC
			}
			d.id, d.open, d.assembling = id, true, false
			d.buf = d.buf[:0]
			status, kind = 0, dvcOpened
		}
		b := append(d.control[:0], 0x10|idWidth)
		b = appendDVCInteger(b, id, idWidth)
		b = binary.LittleEndian.AppendUint32(b, status)
		return dvcEvent{kind: kind, id: id, response: b}, nil
	case 4:
		if !d.open || id != d.id || len(r.b) != 0 {
			return dvcEvent{}, errDVC
		}
		d.open, d.assembling = false, false
		d.buf = d.buf[:0]
		b := appendDVCInteger(append(d.control[:0], 0x40|idWidth), id, idWidth)
		return dvcEvent{kind: dvcClosed, id: id, response: b}, nil
	case 2, 3:
		if !d.open || id != d.id {
			return dvcEvent{}, errDVC
		}
		if cmd == 2 {
			if d.assembling {
				return dvcEvent{}, errDVC
			}
			n := readDVCInteger(&r, (header>>2)&3)
			if r.err != nil || n == 0 || uint64(n) > uint64(d.limit) || uint64(len(r.b)) > uint64(n) || len(r.b) == 0 {
				return dvcEvent{}, errDVC
			}
			d.total, d.assembling = n, true
			if uint64(cap(d.buf)) < uint64(n) {
				d.buf = make([]byte, 0, int(n))
			}
			d.buf = d.buf[:0]
		} else if !d.assembling {
			if len(r.b) > d.limit {
				return dvcEvent{}, errDVC
			}
			return dvcEvent{kind: dvcMessage, id: id, data: r.b}, nil
		}
		if len(r.b) == 0 || uint64(len(d.buf))+uint64(len(r.b)) > uint64(d.total) {
			return dvcEvent{}, errDVC
		}
		d.buf = append(d.buf, r.b...)
		if uint64(len(d.buf)) == uint64(d.total) {
			d.assembling = false
			return dvcEvent{kind: dvcMessage, id: id, data: d.buf}, nil
		}
		return dvcEvent{}, nil
	case 6, 7:
		return dvcEvent{}, &ProtocolError{"server sent unnegotiated RDP8-Lite DVC compression"}
	default:
		return dvcEvent{}, &ProtocolError{"server sent an unsupported dynamic channel command"}
	}
}

// dvcSender is independent of receive state and serializes timer/reader
// writes. emit must consume the packet synchronously, without retaining it.
type dvcSender struct {
	mu  sync.Mutex
	buf [1600]byte
}

func (s *dvcSender) send(id uint32, data []byte, emit func([]byte) error) error {
	if uint64(len(data)) > 0xffffffff {
		return errDVC
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idWidth := dvcIntegerWidth(id)
	first, fragmented := true, len(data) > 1590
	for first || len(data) > 0 {
		header := byte(0x30) | idWidth
		if first && fragmented {
			header = 0x20 | idWidth | dvcIntegerWidth(uint32(len(data)))<<2
		}
		packet := appendDVCInteger(append(s.buf[:0], header), id, idWidth)
		if first && fragmented {
			packet = appendDVCInteger(packet, uint32(len(data)), (header>>2)&3)
		}
		n := min(1590, len(data))
		packet = append(packet, data[:n]...)
		if err := emit(packet); err != nil {
			return err
		}
		data, first = data[n:], false
	}
	return nil
}
