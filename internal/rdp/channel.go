package rdp

import "encoding/binary"

var errChannel = &ProtocolError{"invalid static virtual channel fragment"}

// staticChannel owns only fragmented messages. Single packets are borrowed
// directly from the transport. A returned message expires at the next read.
type staticChannel struct {
	buf               []byte
	total             uint32
	limit             int
	active, suspended bool
}

func (c *staticChannel) accept(packet []byte) ([]byte, bool, error) {
	if len(packet) < 8 {
		return nil, false, errChannel
	}
	n, flags := binary.LittleEndian.Uint32(packet), binary.LittleEndian.Uint32(packet[4:])
	data := packet[8:]
	// MPPC was not negotiated for the static channel. SHOW_PROTOCOL and
	// SHADOW_PERSISTENT have no effect on this endpoint's data framing.
	if flags&^uint32(0xf3) != 0 {
		return nil, false, errChannel
	}
	if flags&0x60 != 0 {
		if flags&0x60 == 0x60 || len(data) != 0 || flags&3 != 0 {
			return nil, false, errChannel
		}
		c.suspended = flags&0x20 != 0
		return nil, false, nil
	}
	if c.limit <= 0 || uint64(n) > uint64(c.limit) {
		return nil, false, errChannel
	}
	first, last := flags&1 != 0, flags&2 != 0
	if first {
		if c.active {
			return nil, false, errChannel
		}
		if last {
			if uint64(n) != uint64(len(data)) {
				return nil, false, errChannel
			}
			return data, true, nil
		}
		if n == 0 || uint64(len(data)) >= uint64(n) {
			return nil, false, errChannel
		}
		c.total, c.active = n, true
		if uint64(cap(c.buf)) < uint64(n) {
			c.buf = make([]byte, 0, int(n))
		}
		c.buf = append(c.buf[:0], data...)
		return nil, false, nil
	}
	if !c.active || n != c.total || len(data) == 0 || uint64(len(c.buf))+uint64(len(data)) > uint64(n) {
		return nil, false, errChannel
	}
	c.buf = append(c.buf, data...)
	if last {
		if uint64(len(c.buf)) != uint64(n) {
			return nil, false, errChannel
		}
		c.active = false
		return c.buf, true, nil
	}
	if uint64(len(c.buf)) == uint64(n) {
		return nil, false, errChannel
	}
	return nil, false, nil
}

// Each DRDYNVC PDU is at most 1600 bytes. Smaller negotiated MCS budgets
// require static-channel fragmentation. Caller handles SUSPEND/RESUME.
func (t *transport) writeVirtualChannel(channels mcsChannels, channel uint16, data []byte) error {
	if len(data) > 1600 {
		return errChannel
	}
	return t.writeStaticChannel(channels, channel, data)
}

// writeStaticChannel fragments a message of any size into chunks of at
// most 1600 bytes (the advertised VCChunkSize), holding the writer so the
// chunks of one message are never interleaved with other writes.
func (t *transport) writeStaticChannel(channels mcsChannels, channel uint16, data []byte) error {
	if uint64(len(data)) > 0xffffffff {
		return errChannel
	}
	t.writer.mu.Lock()
	defer t.writer.mu.Unlock()
	chunk := 1600
	if channels.maxPDU != 0 {
		if channels.maxPDU <= 16 {
			return errChannel
		}
		chunk = min(chunk, int(channels.maxPDU)-16)
	}
	total, first := len(data), true
	for first || len(data) > 0 {
		n := min(len(data), chunk)
		flags := uint32(0)
		if channel != 0 && channel == channels.cliprdr {
			flags |= 0x10 // CHANNEL_FLAG_SHOW_PROTOCOL, as the channel options declare
		}
		if first {
			flags |= 1
		}
		if n == len(data) {
			flags |= 2
		}
		b := t.writer.channel[:8]
		binary.LittleEndian.PutUint32(b, uint32(total))
		binary.LittleEndian.PutUint32(b[4:], flags)
		b = append(b, data[:n]...)
		packet, err := appendMCSData(t.writer.buf[:0], channels.user, channel, b)
		if err != nil {
			return err
		}
		if err := t.writeLocked(packet); err != nil {
			return err
		}
		data, first = data[n:], false
	}
	return nil
}
