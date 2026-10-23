package rdp

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"sync"
	"time"
	"unicode/utf16"
)

var errMCS = &ProtocolError{"invalid MCS or GCC connection response"}

type mcsChannels struct {
	user, io, drdynvc, message uint16
	cliprdr                    uint16 // zero when clipboard sharing is off
	rdpsnd, rdpdr              uint16 // zero when audio is off
	maxPDU                     uint32
	// static holds the server's IDs in the order of staticChannels(cfg);
	// assign copies them into the named fields above.
	static      [4]uint16
	staticCount int
}

type staticChannelDef struct {
	name    string
	options uint32
}

// staticChannels lists the static channels requested, in GCC order.
// drdynvc is always first. cliprdr needs SHOW_PROTOCOL on both the option
// and every chunk sent, or Windows ignores the client's messages.
func staticChannels(cfg Config) []staticChannelDef {
	defs := []staticChannelDef{{"drdynvc", 0x80000000}} // initialized, no MPPC bulk compression
	if cfg.Clipboard {
		defs = append(defs, staticChannelDef{"cliprdr", 0x80a00000}) // initialized, compress RDP, show protocol
	}
	if cfg.Audio {
		// Windows redirects audio only when device redirection is present too.
		defs = append(defs, staticChannelDef{"rdpsnd", 0x80800000}, staticChannelDef{"rdpdr", 0x80800000})
	}
	return defs
}

// assign maps the server's IDs to channel names. The server must answer
// every requested channel.
func (c *mcsChannels) assign(defs []staticChannelDef) error {
	if c.staticCount != len(defs) {
		return &ProtocolError{"server assigned a different number of static channels than requested"}
	}
	for i, def := range defs {
		id := c.static[i]
		switch def.name {
		case "drdynvc":
			c.drdynvc = id
		case "cliprdr":
			c.cliprdr = id
		case "rdpsnd":
			c.rdpsnd = id
		case "rdpdr":
			c.rdpdr = id
		}
	}
	return nil
}

func initialSize(cfg Config) (image.Point, error) {
	size := cfg.DesktopSize
	if size == (image.Point{}) {
		size = image.Pt(1280, 720)
	}
	if size.X < 200 || size.Y < 200 || size.X > 8192 || size.Y > 8192 || size.X*size.Y > 32<<20 {
		return image.Point{}, errors.New("rdp: desktop dimensions exceed the supported pixel budget")
	}
	return size, nil
}

func utf16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	return b
}

func gccBlock(dst []byte, typ uint16, data []byte) []byte {
	dst = binary.LittleEndian.AppendUint16(dst, typ)
	dst = binary.LittleEndian.AppendUint16(dst, uint16(len(data)+4))
	return append(dst, data...)
}

func clientGCC(cfg Config, selected securityProtocol, extended bool) ([]byte, error) {
	size, err := initialSize(cfg)
	if err != nil {
		return nil, err
	}
	scale := cfg.DesktopScale
	if scale == 0 {
		scale = 100
	}
	if scale < 100 || scale > 500 {
		return nil, errors.New("rdp: desktop scale must be between 100 and 500 percent")
	}
	core := make([]byte, 230) // TS_UD_CS_CORE through deviceScaleFactor
	le := binary.LittleEndian
	le.PutUint32(core, 0x80004) // RDP 8.1
	le.PutUint16(core[4:], uint16(size.X))
	le.PutUint16(core[6:], uint16(size.Y))
	le.PutUint16(core[8:], 0xca01)
	le.PutUint16(core[10:], 0xaa03)
	layout := cfg.KeyboardLayout
	if layout == 0 {
		layout = 0x409
	}
	le.PutUint32(core[12:], layout)
	le.PutUint32(core[16:], 19045)
	copy(core[20:52], utf16LE("MIRAGE"))
	le.PutUint32(core[52:], 4)
	le.PutUint32(core[60:], 12)
	le.PutUint16(core[128:], 0xca04)
	le.PutUint16(core[130:], 1)
	le.PutUint16(core[136:], 24)
	le.PutUint16(core[138:], 0x0f)
	le.PutUint16(core[140:], 0x1e3) // ERRINFO, 32bpp, LAN, monitors, auto-detect, GFX
	core[206] = 6                   // CONNECTION_TYPE_LAN
	le.PutUint32(core[208:], uint32(selected))
	// Estimate physical size using the requested logical DPI. This also
	// sends the complete optional core tail (some xrdp releases read past
	// shorter core blocks into the following GCC security block).
	le.PutUint32(core[212:], uint32(size.X)*2540/(96*scale))
	le.PutUint32(core[216:], uint32(size.Y)*2540/(96*scale))
	le.PutUint32(core[222:], scale)
	le.PutUint32(core[226:], 100)
	blocks := gccBlock(nil, 0xc001, core)
	blocks = gccBlock(blocks, 0xc002, make([]byte, 8)) // TLS: no Standard RDP encryption
	defs := staticChannels(cfg)
	network := le.AppendUint32(nil, uint32(len(defs)))
	for _, def := range defs {
		var name [8]byte
		copy(name[:], def.name)
		network = append(network, name[:]...)
		network = le.AppendUint32(network, def.options)
	}
	blocks = gccBlock(blocks, 0xc003, network)
	if extended {
		blocks = gccBlock(blocks, 0xc006, make([]byte, 4))
	}
	conference := []byte{0, 8, 0, 16, 0, 1, 0xc0, 0, 'D', 'u', 'c', 'a'}
	conference = appendPERLength(conference, len(blocks))
	conference = append(conference, blocks...)
	data := appendPERLength([]byte{0, 5, 0, 20, 124, 0, 1}, len(conference))
	return append(data, conference...), nil
}

func mcsConnectInitial(cfg Config, selected securityProtocol, extended bool) ([]byte, error) {
	gcc, err := clientGCC(cfg, selected, extended)
	if err != nil {
		return nil, err
	}
	body := []byte{4, 1, 1, 4, 1, 1, 1, 1, 0xff}
	for _, values := range [][]uint32{
		{34, 2, 0, 1, 0, 1, 65535, 2},
		{1, 1, 1, 1, 0, 1, 1056, 2},
		{65535, 64535, 65535, 1, 0, 1, 65535, 2},
	} {
		var params []byte
		for _, value := range values {
			params = appendBERInteger(params, value)
		}
		body = appendBER(body, 0x30, params)
	}
	body = appendBER(body, 4, gcc)
	return appendBER(nil, 0x7f65, body), nil
}

func serverGCC(data []byte, extended bool) (mcsChannels, error) {
	r := wireReader{b: data}
	if !bytes.Equal(r.take(7), []byte{0, 5, 0, 20, 124, 0, 1}) {
		return mcsChannels{}, errMCS
	}
	r.perLength() // T.124 connectPDU length is explicitly ignored by RDP clients.
	if r.u8() != 0x14 {
		return mcsChannels{}, errMCS
	}
	r.take(2)      // nodeID
	r.perInteger() // tag
	if r.u8() != 0 || r.u8() != 1 || r.u8() != 0xc0 || r.u8() != 0 || !bytes.Equal(r.take(4), []byte("McDn")) {
		return mcsChannels{}, errMCS
	}
	n := r.perLength()
	if r.err != nil || n != len(r.b) {
		return mcsChannels{}, errMCS
	}
	var channels mcsChannels
	seen := make(map[uint16]bool)
	for len(r.b) > 0 {
		header := r.take(4)
		if r.err != nil {
			return mcsChannels{}, errMCS
		}
		typ, size := binary.LittleEndian.Uint16(header), int(binary.LittleEndian.Uint16(header[2:]))
		if size < 4 || seen[typ] {
			return mcsChannels{}, errMCS
		}
		seen[typ] = true
		block := r.take(size - 4)
		if r.err != nil {
			return mcsChannels{}, errMCS
		}
		switch typ {
		case 0x0c01:
			if (len(block) != 4 && len(block) != 8 && len(block) != 12) || binary.LittleEndian.Uint32(block) < 0x80004 {
				return mcsChannels{}, errMCS
			}
			// Client requested both SSL and HYBRID, regardless of the selected protocol.
			if len(block) >= 8 && binary.LittleEndian.Uint32(block[4:]) != uint32(securityTLS|securityHybrid) {
				return mcsChannels{}, errMCS
			}
		case 0x0c02:
			if len(block) != 8 || binary.LittleEndian.Uint32(block) != 0 || binary.LittleEndian.Uint32(block[4:]) != 0 {
				return mcsChannels{}, errStandardSecurity
			}
		case 0x0c03:
			// MCSChannelId, channelCount, the IDs, and 2 pad bytes if odd.
			if len(block) < 4 {
				return mcsChannels{}, errMCS
			}
			count := int(binary.LittleEndian.Uint16(block[2:]))
			if count < 1 || count > len(channels.static) || len(block) != 4+2*count+2*(count%2) {
				return mcsChannels{}, errMCS
			}
			channels.io, channels.staticCount = binary.LittleEndian.Uint16(block), count
			for i := range count {
				channels.static[i] = binary.LittleEndian.Uint16(block[4+2*i:])
			}
			channels.drdynvc = channels.static[0]
		case 0x0c04:
			if !extended || len(block) != 2 {
				return mcsChannels{}, errMCS
			}
			channels.message = binary.LittleEndian.Uint16(block)
		}
	}
	if !seen[0x0c01] || !seen[0x0c02] || !seen[0x0c03] || channels.io < 1001 ||
		(channels.message != 0 && channels.message < 1001) {
		return mcsChannels{}, errMCS
	}
	// Every channel ID is distinct and in the dynamic MCS range.
	ids := append([]uint16{channels.io}, channels.static[:channels.staticCount]...)
	if channels.message != 0 {
		ids = append(ids, channels.message)
	}
	for i, id := range ids {
		if id < 1001 {
			return mcsChannels{}, errMCS
		}
		for _, other := range ids[:i] {
			if id == other {
				return mcsChannels{}, errMCS
			}
		}
	}
	return channels, nil
}

func parseConnectResponse(data []byte, extended bool) (mcsChannels, error) {
	r := wireReader{b: data}
	body := r.ber(0x7f66)
	if r.err != nil || len(r.b) != 0 {
		return mcsChannels{}, errMCS
	}
	r = wireReader{b: body}
	if !bytes.Equal(r.ber(10), []byte{0}) {
		return mcsChannels{}, errMCS
	}
	r.berInteger()
	params := wireReader{b: r.ber(0x30)}
	var values [8]uint32
	for i := range values {
		values[i] = params.berInteger()
	}
	if params.err != nil || len(params.b) != 0 || values[6] < 1056 || values[7] != 2 {
		return mcsChannels{}, errMCS
	}
	gcc := r.ber(4)
	if r.err != nil || len(r.b) != 0 {
		return mcsChannels{}, errMCS
	}
	channels, err := serverGCC(gcc, extended)
	if err != nil {
		return mcsChannels{}, err
	}
	channels.maxPDU = min(values[6], maxPacketSize-7)
	return channels, nil
}

// transportWriter is shared by handshake, input and control writes. The
// fixed scratch is reused; no packet allocation occurs after transport setup.
type transportWriter struct {
	mu      sync.Mutex
	buf     [maxPacketSize]byte
	channel [1608]byte
}

func (t *transport) writeMCSPDU(data []byte) error {
	if len(data) > maxPacketSize-7 {
		return errPacketLength
	}
	t.writer.mu.Lock()
	defer t.writer.mu.Unlock()
	b := t.writer.buf[:7]
	b[0], b[1], b[4], b[5], b[6] = 3, 0, 2, 0xf0, 0x80
	binary.BigEndian.PutUint16(b[2:4], uint16(len(data)+7))
	b = append(b, data...)
	return t.writeLocked(b)
}

func (t *transport) readMCSPDU() ([]byte, error) {
	p, err := t.reader.next()
	if err != nil {
		return nil, err
	}
	if p.fastPath || len(p.payload) < 3 || !bytes.Equal(p.payload[:3], []byte{2, 0xf0, 0x80}) {
		return nil, errMCS
	}
	return p.payload[3:], nil
}

func (t *transport) connectMCS(ctx context.Context, cfg Config) (result mcsChannels, resultErr error) {
	progress := newConnectionProgress(cfg, "mcs-gcc")
	defer func() { resultErr = progress.finish(resultErr) }()
	if deadline, ok := ctx.Deadline(); ok {
		if err := t.conn.SetDeadline(deadline); err != nil {
			return mcsChannels{}, err
		}
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { t.conn.NetConn().Close(); close(done) })
	defer func() {
		if !stop() {
			<-done
		}
		resultErr = handshakeError(ctx, resultErr)
		if resultErr == nil {
			resultErr = t.conn.SetDeadline(time.Time{})
		}
		if resultErr != nil {
			result = mcsChannels{}
		}
	}()
	extended := t.negotiation.flags&1 != 0
	initial, err := mcsConnectInitial(cfg, t.negotiation.protocol, extended)
	if err != nil {
		return mcsChannels{}, err
	}
	if err := t.writeMCSPDU(initial); err != nil {
		return mcsChannels{}, err
	}
	progress.next("mcs-connect-response")
	response, err := t.readMCSPDU()
	if err != nil {
		return mcsChannels{}, err
	}
	channels, err := parseConnectResponse(response, extended)
	if err != nil {
		return mcsChannels{}, err
	}
	if err := channels.assign(staticChannels(cfg)); err != nil {
		return mcsChannels{}, err
	}
	if err := t.writeMCSPDU([]byte{4, 1, 0, 1, 0}); err != nil {
		return mcsChannels{}, err
	}
	if err := t.writeMCSPDU([]byte{0x28}); err != nil {
		return mcsChannels{}, err
	}
	progress.next("mcs-attach-user")
	attached, err := t.readMCSPDU()
	if err != nil {
		return mcsChannels{}, err
	}
	if len(attached) != 4 || attached[0] != 0x2e || attached[1] != 0 {
		return mcsChannels{}, errMCS
	}
	userOffset := uint32(binary.BigEndian.Uint16(attached[2:]))
	if userOffset > 65535-1001 {
		return mcsChannels{}, errMCS
	}
	channels.user = uint16(userOffset + 1001)
	joins := append([]uint16{channels.user, channels.io, channels.message}, channels.static[:channels.staticCount]...)
	for _, channel := range joins[1:] {
		if channel == channels.user {
			return mcsChannels{}, errMCS
		}
	}
	for _, channel := range joins {
		if channel == 0 {
			continue
		}
		request := []byte{0x38, byte(userOffset >> 8), byte(userOffset), byte(channel >> 8), byte(channel)}
		if err := t.writeMCSPDU(request); err != nil {
			return mcsChannels{}, err
		}
		progress.next("mcs-channel-join")
		joined, err := t.readMCSPDU()
		if err != nil {
			return mcsChannels{}, err
		}
		if len(joined) != 8 || joined[0] != 0x3e || joined[1] != 0 || binary.BigEndian.Uint16(joined[2:]) != uint16(userOffset) ||
			binary.BigEndian.Uint16(joined[4:]) != channel || binary.BigEndian.Uint16(joined[6:]) != channel {
			return mcsChannels{}, errMCS
		}
	}
	return channels, nil
}
