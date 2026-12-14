package rdp

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"time"
)

// earlyData owns data received during activation. It must be dispatched
// in arrival order before the normal reader continues. Handshake storage
// is bounded independently of the steady-state channel/graphics buffers.
type earlyData struct {
	channel uint16
	data    []byte
}

type activation struct {
	demand     demandActive
	autoDetect autoDetect
	license    licenseExchange
	early      []earlyData
	earlyBytes int
}

func (a *activation) retain(channel uint16, data []byte) error {
	if len(a.early) >= 8192 || len(data) > 16<<20-a.earlyBytes {
		return &ProtocolError{"too much channel/graphics data during activation"}
	}
	a.early = append(a.early, earlyData{channel, bytes.Clone(data)})
	a.earlyBytes += len(data)
	return nil
}

func (t *transport) sendActivation(cfg Config, channels mcsChannels, demand demandActive) error {
	if err := t.writeData(channels, channels.io, confirmActive(cfg, demand, channels.user)); err != nil {
		return err
	}
	var scratch [32]byte
	for _, pdu := range []struct {
		typ  byte
		body []byte
	}{
		{0x1f, []byte{1, 0, 0xea, 3}},           // Synchronize, target server 1002
		{0x14, []byte{4, 0, 0, 0, 0, 0, 0, 0}},  // Cooperate
		{0x14, []byte{1, 0, 0, 0, 0, 0, 0, 0}},  // Request Control
		{0x27, []byte{0, 0, 0, 0, 3, 0, 50, 0}}, // Font List, no cached fonts
	} {
		packet := appendShareData(scratch[:0], demand.shareID, channels.user, pdu.typ, pdu.body)
		if err := t.writeData(channels, channels.io, packet); err != nil {
			return err
		}
	}
	return nil
}

// activate finishes secure settings exchange and base-protocol activation.
// Dial calls it before Run can dispatch retained channel/graphics data.
func (t *transport) activate(ctx context.Context, cfg Config, channels mcsChannels) (result *activation, resultErr error) {
	progress := newConnectionProgress(cfg, "settings")
	defer func() { resultErr = progress.finish(resultErr) }()
	if deadline, ok := ctx.Deadline(); ok {
		if err := t.conn.SetDeadline(deadline); err != nil {
			return nil, err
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
			result = nil
		}
	}()
	local, ok := t.conn.LocalAddr().(*net.TCPAddr)
	if !ok {
		return nil, &ProtocolError{"client address is not TCP"}
	}
	address, ok := netip.AddrFromSlice(local.IP)
	if !ok {
		return nil, &ProtocolError{"invalid TCP client address"}
	}
	_, offset := time.Now().Zone()
	info, err := clientInfo(cfg, address, offset)
	if err != nil {
		return nil, err
	}
	err = t.writeData(channels, channels.io, info)
	clear(info)
	if err != nil {
		return nil, err
	}
	a := &activation{}
	progress.next("licensing")
	defer func() { clear(a.license.key[:]); clear(a.license.salt[:]) }()
	licensed, demanded, synchronized, cooperated, granted := false, false, false, false, false
	for {
		pdu, err := t.readMCSPDU()
		if err != nil {
			return nil, err
		}
		data, err := parseMCSData(pdu)
		if err != nil {
			return nil, err
		}
		if channels.message != 0 && data.channel == channels.message {
			response, err := a.autoDetect.handle(data.payload, time.Now())
			if err != nil {
				return nil, err
			}
			if response != nil {
				if err := t.writeData(channels, channels.message, response); err != nil {
					return nil, err
				}
			}
			continue
		}
		a.autoDetect.received(len(data.payload))
		if data.channel == channels.drdynvc {
			if err := a.retain(data.channel, data.payload); err != nil {
				return nil, err
			}
			continue
		}
		if data.channel != channels.io {
			return nil, &ProtocolError{"server sent data on an unjoined channel"}
		}
		if !licensed {
			response, done, err := a.license.accept(data.payload, cfg.Username)
			if err != nil {
				return nil, err
			}
			if response != nil {
				if err = t.writeData(channels, channels.io, response); err != nil {
					return nil, err
				}
			}
			licensed = done
			if done {
				progress.next("demand-active")
			}
			continue
		}
		for remaining := data.payload; len(remaining) > 0; {
			before := remaining
			share, rest, err := nextShare(remaining)
			if err != nil {
				return nil, err
			}
			remaining = rest
			switch share.typ {
			case 0: // T.128 FlowPDU: ignored by RDP
				continue
			case 1:
				if demanded {
					return nil, &ProtocolError{"duplicate Demand Active during activation"}
				}
				a.demand, err = parseDemandActive(share.body)
				if err != nil {
					return nil, err
				}
				progress.next("capabilities-activation")
				if err := t.sendActivation(cfg, channels, a.demand); err != nil {
					return nil, err
				}
				demanded = true
			case 7:
				if !demanded {
					return nil, errNotActive
				}
				typ, body, err := parseShareData(share, a.demand.shareID)
				if err != nil {
					return nil, err
				}
				switch typ {
				case 0x1f:
					// targetUser MUST be ignored by a client (3.2.5.3.15).
					if len(body) != 4 || binary.LittleEndian.Uint16(body) != 1 {
						return nil, errShare
					}
					synchronized = true
				case 0x14:
					if len(body) != 8 {
						return nil, errShare
					}
					switch binary.LittleEndian.Uint16(body) {
					case 4:
						cooperated = true
					case 2:
						granted = true
					default:
						return nil, &ProtocolError{"unexpected control action during activation"}
					}
				case 0x28:
					if len(body) != 8 || !synchronized || !cooperated || !granted {
						return nil, &ProtocolError{"Font Map arrived before activation completed"}
					}
					if len(remaining) > 0 {
						if err := a.retain(channels.io, remaining); err != nil {
							return nil, err
						}
					}
					return a, nil
				case 0x2f:
					if err := serverError(body); err != nil {
						return nil, err
					}
				default:
					if err := a.retain(channels.io, before[:len(before)-len(rest)]); err != nil {
						return nil, err
					}
				}
			default:
				return nil, &ProtocolError{"unexpected share PDU during activation"}
			}
		}
	}
}
