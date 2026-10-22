package rdp

import (
	"encoding/binary"
	"errors"
	"strings"
	"sync"
	"unicode/utf16"
)

// MS-RDPECLIP message types and flags.
const (
	cbMonitorReady       uint16 = 1
	cbFormatList         uint16 = 2
	cbFormatListResponse uint16 = 3
	cbFormatDataRequest  uint16 = 4
	cbFormatDataResponse uint16 = 5
	cbClipCaps           uint16 = 7

	cbResponseOK   uint16 = 1
	cbResponseFail uint16 = 2

	cbUseLongFormatNames uint32 = 2

	cfText        uint32 = 1
	cfUnicodeText uint32 = 13

	maxClipboardMessage = 16 << 20
)

var errClipboard = &ProtocolError{"invalid clipboard PDU"}

// ErrClipboardUnavailable means clipboard sharing is off or the server has
// not started it yet; the text is offered once it does.
var ErrClipboardUnavailable = errors.New("rdp: clipboard is not available yet")

// clipboardChannel shares plain text over cliprdr. The reader owns the
// static channel; the UI publishes local text through Client.CutText.
// Local text is offered lazily: its contents travel only when Windows
// pastes and requests them.
type clipboardChannel struct {
	static staticChannel // reader-owned reassembly

	mu        sync.Mutex
	ready     bool // Monitor Ready received and our capabilities sent
	longNames bool // both sides use long format names
	local     string
	hasLocal  bool
	requested uint32 // format of an outstanding data request, or zero
}

func clipboardPDU(dst []byte, typ, flags uint16, data []byte) []byte {
	dst = binary.LittleEndian.AppendUint16(dst, typ)
	dst = binary.LittleEndian.AppendUint16(dst, flags)
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(data)))
	return append(dst, data...)
}

// clipboardCaps advertises version 2 with long format names.
func clipboardCaps() []byte {
	b := binary.LittleEndian.AppendUint16(nil, 1) // cCapabilitiesSets
	b = append(b, 0, 0)
	b = binary.LittleEndian.AppendUint16(b, 1)  // CB_CAPSTYPE_GENERAL
	b = binary.LittleEndian.AppendUint16(b, 12) // lengthCapability
	b = binary.LittleEndian.AppendUint32(b, 2)  // CB_CAPS_VERSION_2
	b = binary.LittleEndian.AppendUint32(b, cbUseLongFormatNames)
	return clipboardPDU(nil, cbClipCaps, 0, b)
}

// clipboardFormats lists CF_UNICODETEXT when text is available, or nothing.
func clipboardFormats(hasText, longNames bool) []byte {
	var b []byte
	if hasText {
		b = binary.LittleEndian.AppendUint32(b, cfUnicodeText)
		if longNames {
			b = append(b, 0, 0) // empty wszFormatName
		} else {
			b = append(b, make([]byte, 32)...)
		}
	}
	return clipboardPDU(nil, cbFormatList, 0, b)
}

// parseClipboardCaps reports whether the server uses long format names.
func parseClipboardCaps(b []byte) (bool, error) {
	le := binary.LittleEndian
	if len(b) < 4 {
		return false, errClipboard
	}
	n := int(le.Uint16(b))
	b = b[4:]
	long := false
	for range n {
		if len(b) < 4 {
			return false, errClipboard
		}
		typ, size := le.Uint16(b), int(le.Uint16(b[2:]))
		if size < 4 || size > len(b) {
			return false, errClipboard
		}
		if typ == 1 && size >= 12 {
			long = le.Uint32(b[8:])&cbUseLongFormatNames != 0
		}
		b = b[size:]
	}
	return long, nil
}

// parseFormatIDs returns the format IDs of a Format List.
func parseFormatIDs(b []byte, longNames bool) ([]uint32, error) {
	le := binary.LittleEndian
	var ids []uint32
	for len(b) > 0 {
		if len(b) < 4 {
			return nil, errClipboard
		}
		ids = append(ids, le.Uint32(b))
		b = b[4:]
		if !longNames {
			if len(b) < 32 {
				return nil, errClipboard
			}
			b = b[32:]
			continue
		}
		for { // a null-terminated UTF-16 name
			if len(b) < 2 {
				return nil, errClipboard
			}
			end := b[0] == 0 && b[1] == 0
			b = b[2:]
			if end {
				break
			}
		}
	}
	return ids, nil
}

// clipboardText encodes text as null-terminated UTF-16LE with CRLF lines.
func clipboardText(text string) []byte {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	u := utf16.Encode([]rune(text))
	b := make([]byte, 2*len(u)+2)
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[2*i:], v)
	}
	return b
}

// decodeClipboardText reads CF_UNICODETEXT or CF_TEXT up to its terminator.
func decodeClipboardText(b []byte, format uint32) string {
	var text string
	if format == cfUnicodeText {
		u := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			v := binary.LittleEndian.Uint16(b[i:])
			if v == 0 {
				break
			}
			u = append(u, v)
		}
		text = string(utf16.Decode(u))
	} else {
		if i := strings.IndexByte(string(b), 0); i >= 0 {
			b = b[:i]
		}
		text = string(b)
	}
	return strings.ReplaceAll(text, "\r\n", "\n")
}

func (c *Client) writeClipboard(pdu []byte) error {
	return c.transport.writeStaticChannel(c.channels, c.channels.cliprdr, pdu)
}

// CutText offers local text to Windows' clipboard.
func (c *Client) CutText(text string) error {
	if c.channels.cliprdr == 0 {
		return ErrClipboardUnavailable
	}
	if len(text) > maxClipboardMessage/4 {
		return errors.New("rdp: clipboard text is too large to share")
	}
	cb := &c.clipboard
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.local, cb.hasLocal = text, true
	if !cb.ready {
		return ErrClipboardUnavailable
	}
	return c.writeClipboard(clipboardFormats(true, cb.longNames))
}

// clipboardData runs on the reader for each cliprdr channel packet.
func (c *Client) clipboardData(packet []byte) error {
	msg, complete, err := c.clipboard.static.accept(packet)
	if err != nil || !complete {
		return err
	}
	le := binary.LittleEndian
	if len(msg) < 8 || uint64(le.Uint32(msg[4:])) != uint64(len(msg)-8) {
		return errClipboard
	}
	typ, flags, data := le.Uint16(msg), le.Uint16(msg[2:]), msg[8:]
	cb := &c.clipboard
	var received *string
	defer func() { // after unlocking: the callback may call back in
		if received != nil {
			c.cfg.OnCutText(*received)
		}
	}()
	cb.mu.Lock()
	defer cb.mu.Unlock()
	switch typ {
	case cbClipCaps:
		long, err := parseClipboardCaps(data)
		if err != nil {
			return err
		}
		cb.longNames = long
	case cbMonitorReady:
		if err := c.writeClipboard(clipboardCaps()); err != nil {
			return err
		}
		cb.ready = true
		return c.writeClipboard(clipboardFormats(cb.hasLocal, cb.longNames))
	case cbFormatList:
		ids, err := parseFormatIDs(data, cb.longNames)
		if err != nil {
			return err
		}
		if err := c.writeClipboard(clipboardPDU(nil, cbFormatListResponse, cbResponseOK, nil)); err != nil {
			return err
		}
		// Windows owns the clipboard now; fetch its text right away so a
		// local paste needs no round trip.
		cb.hasLocal, cb.requested = false, 0
		for _, want := range [...]uint32{cfUnicodeText, cfText} {
			for _, id := range ids {
				if id == want && cb.requested == 0 {
					cb.requested = want
				}
			}
		}
		if cb.requested != 0 {
			return c.writeClipboard(clipboardPDU(nil, cbFormatDataRequest, 0, le.AppendUint32(nil, cb.requested)))
		}
	case cbFormatDataRequest:
		if len(data) != 4 {
			return errClipboard
		}
		if le.Uint32(data) != cfUnicodeText || !cb.hasLocal {
			return c.writeClipboard(clipboardPDU(nil, cbFormatDataResponse, cbResponseFail, nil))
		}
		return c.writeClipboard(clipboardPDU(nil, cbFormatDataResponse, cbResponseOK, clipboardText(cb.local)))
	case cbFormatDataResponse:
		format := cb.requested
		cb.requested = 0
		if format != 0 && flags&cbResponseOK != 0 && c.cfg.OnCutText != nil {
			text := decodeClipboardText(data, format)
			received = &text
		}
	}
	// Format List Responses, temporary directories, file contents and
	// locks (never negotiated) need no action.
	return nil
}
