package rdp

import "encoding/binary"

var errFastOutput = &ProtocolError{"invalid, compressed or out-of-sequence fast-path output"}

// fastOutput reassembles at most one update at a time. The limit matches
// our Multifragment Update capability. Dispatch must consume borrowed bytes
// synchronously, before the next transport read or fragment.
type fastOutput struct {
	buf            []byte
	code           byte
	active, failed bool
}

func (f *fastOutput) accept(p packet, dispatch func(byte, []byte) error) (err error) {
	if f.failed || !p.fastPath || p.header != 0 {
		return errFastOutput
	}
	defer func() {
		if err != nil {
			f.failed = true
		}
	}()
	for data := p.payload; len(data) > 0; {
		h := data[0]
		data = data[1:]
		code, fragment, compression := h&15, h>>4&3, h>>6
		if compression != 0 {
			if compression != 2 || len(data) == 0 || data[0] != 0 {
				return errFastOutput
			}
			data = data[1:] // no bulk compression was negotiated
		}
		if len(data) < 2 {
			return errFastOutput
		}
		n := int(binary.LittleEndian.Uint16(data))
		data = data[2:]
		if n > len(data) {
			return errFastOutput
		}
		body := data[:n]
		data = data[n:]
		switch fragment {
		case 0:
			if f.active {
				return errFastOutput
			}
			if err = dispatch(code, body); err != nil {
				return err
			}
		case 2:
			if f.active || len(body) == 0 {
				return errFastOutput
			}
			f.code, f.active = code, true
			f.buf = append(f.buf[:0], body...)
		case 1, 3:
			if !f.active || code != f.code || len(body) == 0 || len(body) > 16<<20-len(f.buf) {
				return errFastOutput
			}
			f.buf = append(f.buf, body...)
			if fragment == 1 {
				f.active = false
				if err = dispatch(code, f.buf); err != nil {
					return err
				}
				f.buf = f.buf[:0]
			}
		}
	}
	return nil
}
