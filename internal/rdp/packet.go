package rdp

import (
	"encoding/binary"
	"io"
)

const maxPacketSize = 65535 // TPKT's 16-bit total length, including its header

var (
	errPacketHeader = &ProtocolError{"invalid TPKT or fast-path header"}
	errPacketLength = &ProtocolError{"invalid TPKT or fast-path length"}
)

type packet struct {
	fastPath bool
	header   byte
	raw      []byte
	payload  []byte
}

// packetReader separates TPKT and fast-path PDUs on the RDP transport. Both
// slices in the returned packet are borrowed until the next read. The
// reader has one owner and allocates its storage once, not for each PDU.
type packetReader struct {
	r   io.Reader
	buf [maxPacketSize]byte
}

func (r *packetReader) next() (packet, error) {
	if _, err := io.ReadFull(r.r, r.buf[:2]); err != nil {
		return packet{}, err
	}
	headerSize, size := 2, 0
	fastPath := r.buf[0] != 3
	if !fastPath {
		if r.buf[1] != 0 {
			return packet{}, errPacketHeader
		}
		if err := r.readRest(2, 4); err != nil {
			return packet{}, err
		}
		headerSize = 4
		size = int(binary.BigEndian.Uint16(r.buf[2:4]))
		// Every TPKT in RDP contains at least a three-byte X.224 TPDU.
		if size < 7 {
			return packet{}, errPacketLength
		}
	} else {
		// TS_FP_UPDATE_PDU.action must be FASTPATH_ACTION_FASTPATH (0).
		if r.buf[0]&3 != 0 {
			return packet{}, errPacketHeader
		}
		size = int(r.buf[1])
		if size&0x80 != 0 {
			if err := r.readRest(2, 3); err != nil {
				return packet{}, err
			}
			headerSize = 3
			size = (size&0x7f)<<8 | int(r.buf[2])
		}
		if size < headerSize {
			return packet{}, errPacketLength
		}
	}
	if err := r.readRest(headerSize, size); err != nil {
		return packet{}, err
	}
	return packet{
		fastPath: fastPath,
		header:   r.buf[0],
		raw:      r.buf[:size],
		payload:  r.buf[headerSize:size],
	}, nil
}

// Once a PDU has started, even an EOF before the next byte is truncation.
// Only next's initial read can report a clean end of stream.
func (r *packetReader) readRest(start, end int) error {
	_, err := io.ReadFull(r.r, r.buf[start:end])
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

// appendTPKT wraps an X.224 TPDU. Callers keep dst as their send scratch.
func appendTPKT(dst, tpdu []byte) ([]byte, error) {
	if len(tpdu) < 3 || len(tpdu) > maxPacketSize-4 {
		return dst, errPacketLength
	}
	size := len(tpdu) + 4
	dst = append(dst, 3, 0, byte(size>>8), byte(size))
	return append(dst, tpdu...), nil
}
