package rdp

import "encoding/binary"

var errEncoding = &ProtocolError{"invalid BER/PER encoding"}

func appendPERLength(dst []byte, n int) []byte {
	if n >= 128 {
		return append(dst, 0x80|byte(n>>8), byte(n))
	}
	return append(dst, byte(n))
}

type wireReader struct {
	b   []byte
	err error
}

func (r *wireReader) take(n int) []byte {
	if r.err != nil || n < 0 || n > len(r.b) {
		r.err = errEncoding
		return nil
	}
	p := r.b[:n]
	r.b = r.b[n:]
	return p
}

func (r *wireReader) u8() byte {
	p := r.take(1)
	if p == nil {
		return 0
	}
	return p[0]
}

func (r *wireReader) perLength() int {
	n := int(r.u8())
	if n&0x80 != 0 {
		n = (n&0x7f)<<8 | int(r.u8())
	}
	return n
}

func (r *wireReader) perInteger() uint32 {
	n := int(r.u8())
	if n < 1 || n > 4 {
		r.err = errEncoding
		return 0
	}
	var value uint32
	for range n {
		value = value<<8 | uint32(r.u8())
	}
	return value
}

func appendBER(dst []byte, tag uint16, data []byte) []byte {
	if tag > 255 {
		dst = append(dst, byte(tag>>8))
	}
	dst = append(dst, byte(tag))
	switch n := len(data); {
	case n < 128:
		dst = append(dst, byte(n))
	case n < 256:
		dst = append(dst, 0x81, byte(n))
	default:
		dst = append(dst, 0x82, byte(n>>8), byte(n))
	}
	return append(dst, data...)
}

func (r *wireReader) ber(tag uint16) []byte {
	if tag > 255 && r.u8() != byte(tag>>8) {
		r.err = errEncoding
	}
	if r.u8() != byte(tag) {
		r.err = errEncoding
	}
	n := int(r.u8())
	if n&0x80 != 0 {
		count := n & 0x7f
		if count == 0 || count > 2 {
			r.err = errEncoding
			return nil
		}
		n = 0
		for range count {
			n = n<<8 | int(r.u8())
		}
	}
	return r.take(n)
}

func (r *wireReader) berInteger() uint32 {
	p := r.ber(2)
	if len(p) < 1 || len(p) > 4 {
		r.err = errEncoding
		return 0
	}
	var value uint32
	for _, v := range p {
		value = value<<8 | uint32(v)
	}
	return value
}

func appendBERInteger(dst []byte, n uint32) []byte {
	var data [4]byte
	binary.BigEndian.PutUint32(data[:], n)
	at := 0
	for at < 3 && data[at] == 0 {
		at++
	}
	return appendBER(dst, 2, data[at:])
}
