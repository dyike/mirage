package rdp

import "encoding/binary"

const zgHistorySize = 2500000

var errZGFX = &ProtocolError{"invalid RDP8 (ZGFX) compressed graphics stream"}

type zgToken struct {
	bits, extra uint8
	match       bool
	base        uint32
}

// MS-RDPEGFX 3.1.9.1.1.5 defines a static prefix code. An eight-bit
// lookup avoids a per-symbol table scan. Unassigned prefixes remain invalid.
var zgTable, zgShortLiteral = zgPrefixTable()

func zgPrefixTable() ([256]zgToken, [256]bool) {
	var table [256]zgToken
	var special [256]bool
	entries := [...]struct {
		code  uint8
		token zgToken
	}{
		{0, zgToken{1, 8, false, 0}},
		{17, zgToken{5, 5, true, 0}}, {18, zgToken{5, 7, true, 32}},
		{19, zgToken{5, 9, true, 160}}, {20, zgToken{5, 10, true, 672}},
		{21, zgToken{5, 12, true, 1696}}, {44, zgToken{6, 14, true, 5792}},
		{45, zgToken{6, 15, true, 22176}}, {92, zgToken{7, 18, true, 54944}},
		{93, zgToken{7, 20, true, 317088}}, {188, zgToken{8, 20, true, 1365664}},
		{189, zgToken{8, 21, true, 2414240}},
		{24, zgToken{5, 0, false, 0}}, {25, zgToken{5, 0, false, 1}},
		{52, zgToken{6, 0, false, 2}}, {53, zgToken{6, 0, false, 3}},
		{54, zgToken{6, 0, false, 255}}, {110, zgToken{7, 0, false, 4}},
		{111, zgToken{7, 0, false, 5}}, {112, zgToken{7, 0, false, 6}},
		{113, zgToken{7, 0, false, 7}}, {114, zgToken{7, 0, false, 8}},
		{115, zgToken{7, 0, false, 9}}, {116, zgToken{7, 0, false, 10}},
		{117, zgToken{7, 0, false, 11}}, {118, zgToken{7, 0, false, 58}},
		{119, zgToken{7, 0, false, 59}}, {120, zgToken{7, 0, false, 60}},
		{121, zgToken{7, 0, false, 61}}, {122, zgToken{7, 0, false, 62}},
		{123, zgToken{7, 0, false, 63}}, {124, zgToken{7, 0, false, 64}},
		{125, zgToken{7, 0, false, 128}}, {252, zgToken{8, 0, false, 12}},
		{253, zgToken{8, 0, false, 56}}, {254, zgToken{8, 0, false, 57}},
		{255, zgToken{8, 0, false, 102}},
	}
	for _, e := range entries {
		start := int(e.code) << (8 - e.token.bits)
		for i := 0; i < 1<<(8-e.token.bits); i++ {
			table[start+i] = e.token
		}
		if !e.token.match && e.token.extra == 0 {
			special[e.token.base] = true
		}
	}
	return table, special
}

type zgBits struct {
	data       []byte
	bit, limit int
	bad        bool
}

func (r *zgBits) peek8() byte {
	at, shift := r.bit>>3, r.bit&7
	if at >= len(r.data) {
		return 0
	}
	v := uint16(r.data[at]) << 8
	if at+1 < len(r.data) {
		v |= uint16(r.data[at+1])
	}
	return byte(v >> (8 - shift))
}

func (r *zgBits) take(n int) uint32 {
	if r.bad || n < 0 || n > 24 || r.bit+n > r.limit {
		r.bad = true
		return 0
	}
	var value uint32
	for n > 0 {
		remaining := 8 - (r.bit & 7)
		count := min(n, remaining)
		part := (r.data[r.bit>>3] >> (remaining - count)) & byte((1<<count)-1)
		value = value<<count | uint32(part)
		r.bit += count
		n -= count
	}
	return value
}

// zgDecoder has one owner. History persists across messages and includes
// uncompressed segments/runs. output is lent until the next decode call.
// limit is a per-connection bound on a complete decompressed DVC message.
type zgDecoder struct {
	history, output []byte
	index, valid    int
	limit           int
	failed          bool
}

func (d *zgDecoder) reserve(n int) error {
	if n < 0 || n > d.limit {
		return errZGFX
	}
	if cap(d.output) < n {
		d.output = make([]byte, 0, n)
	}
	if d.history == nil {
		d.history = make([]byte, zgHistorySize)
	}
	return nil
}

func (d *zgDecoder) record(data []byte) {
	for len(data) > 0 {
		n := min(len(data), len(d.history)-d.index)
		copy(d.history[d.index:], data[:n])
		d.index = (d.index + n) % len(d.history)
		d.valid = min(len(d.history), d.valid+n)
		data = data[n:]
	}
}

func (d *zgDecoder) decode(data []byte) (out []byte, err error) {
	if d.failed {
		return nil, errZGFX
	}
	defer func() {
		if err != nil {
			d.failed = true
			out = nil
		}
	}()
	if d.limit <= 0 || len(data) < 2 {
		return nil, errZGFX
	}
	d.output = d.output[:0]
	if data[0] == 0xe0 {
		if err := d.reserve(min(d.limit, 65535)); err != nil {
			return nil, err
		}
		if err := d.segment(data[1:]); err != nil {
			return nil, err
		}
		return d.output, nil
	}
	if data[0] != 0xe1 || len(data) < 7 {
		return nil, errZGFX
	}
	count, size := int(binary.LittleEndian.Uint16(data[1:])), uint64(binary.LittleEndian.Uint32(data[3:]))
	if count == 0 || count > (len(data)-7)/5 || size > uint64(d.limit) {
		return nil, errZGFX
	}
	if err := d.reserve(int(size)); err != nil {
		return nil, err
	}
	remaining := data[7:]
	for range count {
		if len(remaining) < 4 {
			return nil, errZGFX
		}
		n := uint64(binary.LittleEndian.Uint32(remaining))
		remaining = remaining[4:]
		if n == 0 || n > uint64(len(remaining)) {
			return nil, errZGFX
		}
		if err := d.segment(remaining[:int(n)]); err != nil {
			return nil, err
		}
		remaining = remaining[int(n):]
		if uint64(len(d.output)) > size {
			return nil, errZGFX
		}
	}
	if len(remaining) != 0 || uint64(len(d.output)) != size {
		return nil, errZGFX
	}
	return d.output, nil
}

func (d *zgDecoder) segment(data []byte) error {
	if len(data) == 0 || len(data) > 65535+1001 || data[0]&^byte(0x20) != 4 {
		return errZGFX
	}
	base := len(d.output)
	if data[0]&0x20 == 0 {
		data = data[1:]
		if len(data) > 65535 || len(data) > d.limit-base || len(data) > cap(d.output)-base {
			return errZGFX
		}
		d.output = append(d.output, data...)
		d.record(data)
		return nil
	}
	if len(data) < 2 || data[len(data)-1] > 7 {
		return errZGFX
	}
	r := zgBits{data: data[1 : len(data)-1], limit: (len(data)-2)*8 - int(data[len(data)-1])}
	if r.limit < 0 {
		return errZGFX
	}
	for r.bit < r.limit {
		token := zgTable[r.peek8()]
		if token.bits == 0 {
			return errZGFX
		}
		r.take(int(token.bits))
		value := token.base + r.take(int(token.extra))
		if r.bad {
			return errZGFX
		}
		if !token.match {
			if token.extra == 8 && zgShortLiteral[value] {
				return errZGFX
			} // reserved long literal
			if len(d.output)-base >= 65535 || len(d.output) >= d.limit || len(d.output) >= cap(d.output) {
				return errZGFX
			}
			b := byte(value)
			d.output = append(d.output, b)
			d.history[d.index] = b
			d.index = (d.index + 1) % len(d.history)
			d.valid = min(len(d.history), d.valid+1)
			continue
		}
		if value == 0 { // raw run, aligned to the next byte after its 15-bit length
			n := int(r.take(15))
			r.take((-r.bit) & 7)
			if r.bad || n > (r.limit-r.bit)/8 || n > 65535-(len(d.output)-base) || n > d.limit-len(d.output) || n > cap(d.output)-len(d.output) {
				return errZGFX
			}
			p := r.data[r.bit/8 : r.bit/8+n]
			d.output = append(d.output, p...)
			d.record(p)
			r.bit += n * 8
			continue
		}
		if value > uint32(d.valid) || value > zgHistorySize {
			return errZGFX
		}
		length := 3
		if r.take(1) != 0 {
			extra := 2
			for r.take(1) != 0 && !r.bad {
				extra++
				if extra > 15 {
					return errZGFX
				}
			}
			length = 1<<extra | int(r.take(extra))
		}
		if r.bad || length > 65535-(len(d.output)-base) || length > d.limit-len(d.output) || length > cap(d.output)-len(d.output) {
			return errZGFX
		}
		at := d.index - int(value)
		if at < 0 {
			at += len(d.history)
		}
		for range length {
			b := d.history[at]
			d.output = append(d.output, b)
			d.history[d.index] = b
			at++
			if at == len(d.history) {
				at = 0
			}
			d.index++
			if d.index == len(d.history) {
				d.index = 0
			}
		}
		d.valid = min(len(d.history), d.valid+length)
	}
	if r.bad {
		return errZGFX
	}
	return nil
}

// Outbound GFX control messages fit a single uncompressed segment.
func appendZGFXRaw(dst, message []byte) ([]byte, error) {
	if len(message) > 65535 {
		return nil, errZGFX
	}
	dst = append(dst, 0xe0, 4)
	return append(dst, message...), nil
}
