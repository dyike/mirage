package rdp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

var errShare = &ProtocolError{"invalid share control/data PDU"}

// appendMCSData builds a complete TLS-protected RDP data packet. The caller
// supplies reusable storage and serializes writes across all channels.
func appendMCSData(dst []byte, user, channel uint16, payload []byte) ([]byte, error) {
	if user < 1001 || channel < 1001 || len(payload) > 32767 {
		return nil, errMCS
	}
	start := len(dst)
	dst = append(dst, 3, 0, 0, 0, 2, 0xf0, 0x80, 0x64)
	dst = binary.BigEndian.AppendUint16(dst, user-1001)
	dst = binary.BigEndian.AppendUint16(dst, channel)
	dst = append(dst, 0x70) // high priority, unsegmented (begin | end)
	dst = appendPERLength(dst, len(payload))
	dst = append(dst, payload...)
	binary.BigEndian.PutUint16(dst[start+2:], uint16(len(dst)-start))
	return dst, nil
}

type mcsData struct {
	initiator, channel uint16
	payload            []byte // valid only until the next transport read
}

func parseMCSData(data []byte) (mcsData, error) {
	if len(data) >= 2 && data[0] == 0x21 { // Disconnect Provider Ultimatum
		return mcsData{}, &ProtocolError{fmt.Sprintf("server disconnected (MCS reason %d)", (data[1]>>5)&7)}
	}
	if len(data) < 7 || data[0] != 0x68 || data[5]&0x3f != 0x30 {
		return mcsData{}, errMCS
	}
	user := uint32(binary.BigEndian.Uint16(data[1:])) + 1001
	channel := binary.BigEndian.Uint16(data[3:])
	r := wireReader{b: data[6:]}
	n := r.perLength()
	if r.err != nil || n != len(r.b) || user > 65535 || channel < 1001 {
		return mcsData{}, errMCS
	}
	return mcsData{uint16(user), channel, r.b}, nil
}

func (t *transport) writeData(channels mcsChannels, channel uint16, payload []byte) error {
	t.writer.mu.Lock()
	defer t.writer.mu.Unlock()
	packet, err := appendMCSData(t.writer.buf[:0], channels.user, channel, payload)
	if err != nil {
		return err
	}
	// Client Info contains the password under TLS. Do not retain it in the
	// common write buffer, even after a failed or partial socket write.
	defer clear(packet)
	if channels.maxPDU != 0 && uint64(len(packet)-7) > uint64(channels.maxPDU) {
		return &ProtocolError{"outgoing MCS data exceeds the server's negotiated PDU budget"}
	}
	return t.writeLocked(packet)
}

func (t *transport) writeLocked(data []byte) error {
	for len(data) > 0 {
		n, err := t.conn.Write(data)
		if err != nil {
			return err
		}
		if n <= 0 || n > len(data) {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

type sharePDU struct {
	typ, source uint16
	body        []byte
}

// nextShare permits multiple share PDUs in one MCS indication without
// retaining or allocating another copy of the decrypted packet.
func nextShare(data []byte) (sharePDU, []byte, error) {
	if len(data) >= 2 && binary.LittleEndian.Uint16(data) == 0x8000 {
		return sharePDU{}, nil, nil // T.128 FlowPDU MUST be ignored
	}
	if len(data) < 6 {
		return sharePDU{}, nil, errShare
	}
	n, typ := int(binary.LittleEndian.Uint16(data)), binary.LittleEndian.Uint16(data[2:])
	if n < 6 || n > len(data) || typ&0xfff0 != 0x10 {
		return sharePDU{}, nil, errShare
	}
	return sharePDU{typ & 15, binary.LittleEndian.Uint16(data[4:]), data[6:n]}, data[n:], nil
}

func appendShareControl(dst []byte, typ, user uint16, body []byte) []byte {
	dst = binary.LittleEndian.AppendUint16(dst, uint16(6+len(body)))
	dst = binary.LittleEndian.AppendUint16(dst, 0x10|typ)
	dst = binary.LittleEndian.AppendUint16(dst, user)
	return append(dst, body...)
}

func appendShareData(dst []byte, shareID uint32, user uint16, typ byte, body []byte) []byte {
	dst = binary.LittleEndian.AppendUint16(dst, uint16(18+len(body)))
	dst = binary.LittleEndian.AppendUint16(dst, 0x17)
	dst = binary.LittleEndian.AppendUint16(dst, user)
	dst = binary.LittleEndian.AppendUint32(dst, shareID)
	dst = append(dst, 0, 1) // pad, STREAM_LOW
	// TS_SHAREDATAHEADER.uncompressedLength excludes the 14-byte header
	// prefix, including the share control header (MS-RDPBCGR 4.1.14).
	dst = binary.LittleEndian.AppendUint16(dst, uint16(4+len(body)))
	dst = append(dst, typ, 0, 0, 0) // no bulk compression negotiated
	return append(dst, body...)
}

func parseShareData(p sharePDU, shareID uint32) (byte, []byte, error) {
	if p.typ != 7 || len(p.body) < 12 || binary.LittleEndian.Uint32(p.body) != shareID {
		return 0, nil, errShare
	}
	b := p.body
	if b[9]&0xe0 != 0 {
		return 0, nil, &ProtocolError{"server sent unnegotiated bulk compression"}
	}
	if b[5] != 1 && b[5] != 2 && b[5] != 4 && !(b[5] == 0 && b[8] == 0x1f) {
		return 0, nil, errShare
	}
	// Microsoft's examples exclude a 14-byte prefix; xrdp 0.10.1 includes
	// the entire 18-byte header in both lengths even without compression.
	// Accept these known forms without trusting either field for slicing.
	n := int(binary.LittleEndian.Uint16(b[6:]))
	compressed := int(binary.LittleEndian.Uint16(b[10:]))
	if (n != 0 && n != len(b)-8 && n != len(b)+6) || (compressed != 0 && compressed != len(b)+6) {
		return 0, nil, errShare
	}
	return b[8], b[12:], nil
}

// ServerError preserves ERRINFO rather than collapsing a server-initiated
// disconnect into EOF. Authentication errors from CredSSP are a different API.
type ServerError struct{ Code uint32 }

func (e *ServerError) Error() string {
	var reason string
	switch e.Code {
	case 1:
		reason = "administrator disconnected the session"
	case 2:
		reason = "administrator logged off the session"
	case 3:
		reason = "idle timeout"
	case 4:
		reason = "session time limit"
	case 5:
		reason = "another connection replaced this session"
	case 6:
		reason = "server is out of memory"
	case 7:
		reason = "server denied the connection"
	case 9:
		reason = "insufficient connection privileges"
	case 0x100:
		reason = "internal protocol error"
	default:
		reason = "server terminated the connection"
	}
	return fmt.Sprintf("rdp: %s (ERRINFO 0x%08x)", reason, e.Code)
}

func serverError(body []byte) error {
	if len(body) != 4 {
		return errShare
	}
	if code := binary.LittleEndian.Uint32(body); code != 0 {
		return &ServerError{Code: code}
	}
	return nil
}

var errNotActive = errors.New("rdp: session is not active")
