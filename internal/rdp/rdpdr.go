package rdp

import (
	"crypto/rand"
	"encoding/binary"
)

// MS-RDPEFS core packet IDs (component RDPDR_CTYP_CORE).
const (
	rdpdrCore               uint16 = 0x4472
	rdpdrServerAnnounce     uint16 = 0x496e
	rdpdrClientIDConfirm    uint16 = 0x4343
	rdpdrClientName         uint16 = 0x434e
	rdpdrDeviceListAnnounce uint16 = 0x4441
	rdpdrServerCapability   uint16 = 0x5350
	rdpdrClientCapability   uint16 = 0x4350

	rdpdrMinorMax          = 13
	rdpdrMinorCapabilities = 5  // capabilities precede the device list
	rdpdrMinorServerID     = 12 // the client echoes the server's client ID
	maxRDPDRMessage        = 64 << 10
)

var errRDPDR = &ProtocolError{"invalid device redirection PDU"}

// deviceRedirection completes the rdpdr handshake and announces no
// devices. Windows enables audio redirection only with rdpdr present.
// It is owned by the reader.
type deviceRedirection struct {
	static                       staticChannel
	minor                        uint16
	announced, confirmed, capped bool
	devicesSent                  bool
}

func rdpdrPDU(packet uint16, body []byte) []byte {
	b := binary.LittleEndian.AppendUint16(nil, rdpdrCore)
	return append(binary.LittleEndian.AppendUint16(b, packet), body...)
}

func (c *Client) writeRDPDR(pdu []byte) error {
	return c.transport.writeStaticChannel(c.channels, c.channels.rdpdr, pdu)
}

// rdpdrGeneralVersion returns the general capability version the server
// offers, 1 or 2, and validates the capability set framing.
func rdpdrGeneralVersion(b []byte) (uint32, error) {
	le := binary.LittleEndian
	if len(b) < 4 {
		return 0, errRDPDR
	}
	n := int(le.Uint16(b))
	b = b[4:]
	version := uint32(1)
	for range n {
		if len(b) < 8 {
			return 0, errRDPDR
		}
		typ, size := le.Uint16(b), int(le.Uint16(b[2:]))
		if size < 8 || size > len(b) {
			return 0, errRDPDR
		}
		if typ == 1 { // CAP_GENERAL_TYPE
			if v := le.Uint32(b[4:]); v == 2 && size == 44 {
				version = 2
			} else if v != 1 || size != 40 {
				return 0, errRDPDR
			}
		}
		b = b[size:]
	}
	if len(b) != 0 {
		return 0, errRDPDR
	}
	return version, nil
}

// rdpdrCapabilities answers with the general set only: no I/O requests
// are supported because no devices are ever announced.
func rdpdrCapabilities(version uint32, minor uint16) []byte {
	le := binary.LittleEndian
	length := uint16(40)
	if version == 2 {
		length = 44
	}
	b := le.AppendUint16(nil, 1) // numCapabilities
	b = append(b, 0, 0)
	b = le.AppendUint16(b, 1) // CAP_GENERAL_TYPE
	b = le.AppendUint16(b, length)
	b = le.AppendUint32(b, version)
	b = append(b, make([]byte, 8)...) // osType, osVersion
	b = le.AppendUint16(b, 1)         // protocolMajorVersion
	b = le.AppendUint16(b, minor)
	b = append(b, make([]byte, 8)...) // ioCode1, ioCode2
	b = le.AppendUint32(b, 2)         // extendedPDU: RDPDR_CLIENT_DISPLAY_NAME_PDU
	b = append(b, make([]byte, 8)...) // extraFlags1, extraFlags2
	if version == 2 {
		b = le.AppendUint32(b, 0) // SpecialTypeDeviceCap
	}
	return rdpdrPDU(rdpdrClientCapability, b)
}

func (c *Client) announceNoDevices() error {
	d := &c.devices
	if !d.confirmed || d.devicesSent || (d.minor >= rdpdrMinorCapabilities && !d.capped) {
		return nil
	}
	d.devicesSent = true
	return c.writeRDPDR(rdpdrPDU(rdpdrDeviceListAnnounce, binary.LittleEndian.AppendUint32(nil, 0)))
}

// rdpdrData runs on the reader for each rdpdr channel packet.
func (c *Client) rdpdrData(packet []byte) error {
	msg, complete, err := c.devices.static.accept(packet)
	if err != nil || !complete {
		return err
	}
	le := binary.LittleEndian
	if len(msg) < 4 {
		return errRDPDR
	}
	if le.Uint16(msg) != rdpdrCore {
		return nil // printer and other components are never announced
	}
	d, body := &c.devices, msg[4:]
	switch le.Uint16(msg[2:]) {
	case rdpdrServerAnnounce:
		if len(body) != 8 || le.Uint16(body) != 1 || le.Uint16(body[2:]) < 2 {
			return errRDPDR
		}
		minor, id := min(le.Uint16(body[2:]), rdpdrMinorMax), le.Uint32(body[4:])
		if le.Uint16(body[2:]) < rdpdrMinorServerID {
			var random [4]byte
			rand.Read(random[:])
			id = le.Uint32(random[:])
		}
		*d = deviceRedirection{static: d.static, minor: minor, announced: true}
		reply := le.AppendUint16(le.AppendUint16(nil, 1), minor)
		if err := c.writeRDPDR(rdpdrPDU(rdpdrClientIDConfirm, le.AppendUint32(reply, id))); err != nil {
			return err
		}
		name := utf16LE("MIRAGE\x00")
		request := le.AppendUint32(nil, 1) // Unicode
		request = le.AppendUint32(request, 0)
		request = le.AppendUint32(request, uint32(len(name)))
		return c.writeRDPDR(rdpdrPDU(rdpdrClientName, append(request, name...)))
	case rdpdrServerCapability:
		if !d.announced {
			return errRDPDR
		}
		version, err := rdpdrGeneralVersion(body)
		if err != nil {
			return err
		}
		if err := c.writeRDPDR(rdpdrCapabilities(version, d.minor)); err != nil {
			return err
		}
		d.capped = true
		return c.announceNoDevices()
	case rdpdrClientIDConfirm:
		if !d.announced || len(body) != 8 || le.Uint16(body) != 1 {
			return errRDPDR
		}
		d.minor = min(le.Uint16(body[2:]), rdpdrMinorMax)
		d.confirmed = true
		return c.announceNoDevices()
	}
	// User Logged On and device replies need nothing: no devices exist.
	return nil
}
