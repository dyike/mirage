package rfb

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/srtp/v3"
)

// mediaLeg is one UDP media stream: SRTP from the server, SRTCP both ways.
// The socket binds the same port number the server named, as Apple's
// viewer does, and connects to it.
type mediaLeg struct {
	conn *net.UDPConn
	rx   *srtp.Context // server to viewer
	tx   *srtp.Context // viewer to server (RTCP); txMu
	txMu sync.Mutex
	ssrc uint32 // ours, for reports

	packets, bytes, rtcpIn, bad atomic.Int64
	refused, sendErrs           atomic.Int64
	err                         atomic.Value // string: why run stopped
	onPacket                    func(h *rtp.Header, payload []byte)
}

func newSRTP(key []byte) (*srtp.Context, error) {
	return srtp.CreateContext(key[:32], key[32:46], srtp.ProtectionProfileAes256CmHmacSha1_80)
}

func openMediaLeg(local, remote netip.Addr, port uint16, rxKey, txKey []byte, ssrc uint32) (*mediaLeg, error) {
	rx, err := newSRTP(rxKey)
	if err != nil {
		return nil, err
	}
	tx, err := newSRTP(txKey)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{
		LocalAddr: net.UDPAddrFromAddrPort(netip.AddrPortFrom(local, port)),
		Control: func(_, _ string, raw syscall.RawConn) error {
			var serr error
			err := raw.Control(func(fd uintptr) {
				serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
				if serr == nil {
					serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEPORT, 1)
				}
			})
			if err != nil {
				return err
			}
			return serr
		},
	}
	c, err := d.DialContext(context.Background(), "udp", netip.AddrPortFrom(remote, port).String())
	if err != nil {
		return nil, err
	}
	conn := c.(*net.UDPConn)
	conn.SetReadBuffer(4 << 20)
	return &mediaLeg{conn: conn, rx: rx, tx: tx, ssrc: ssrc}, nil
}

// sendRTCP protects and sends one compound RTCP packet.
func (l *mediaLeg) sendRTCP(pkts ...rtcp.Packet) error {
	raw, err := rtcp.Marshal(pkts)
	if err != nil {
		return err
	}
	return l.sendRaw(raw)
}

// requestKeyframe asks for a keyframe: AVConference takes a legacy FIR
// (payload type 192 with only the sender's SSRC) after a receiver report,
// and rejects a datagram that starts with the FIR.
func (l *mediaLeg) requestKeyframe() error {
	raw, err := rtcp.Marshal([]rtcp.Packet{&rtcp.ReceiverReport{SSRC: l.ssrc}})
	if err != nil {
		return err
	}
	return l.sendRaw(be.AppendUint32(append(raw, 0x80, 192, 0, 1), l.ssrc))
}

func (l *mediaLeg) sendRaw(raw []byte) error {
	l.txMu.Lock()
	defer l.txMu.Unlock()
	out, err := l.tx.EncryptRTCP(nil, raw, nil)
	if err != nil {
		return err
	}
	_, err = l.conn.Write(out)
	return err
}

// run reads until the socket closes, reporting every second.
func (l *mediaLeg) run(done <-chan struct{}) {
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			if l.sendRTCP(&rtcp.ReceiverReport{SSRC: l.ssrc}) != nil {
				l.sendErrs.Add(1)
			}
			select {
			case <-done:
				return
			case <-t.C:
			}
		}
	}()
	buf := make([]byte, 65536)
	var h rtp.Header
	for {
		n, err := l.conn.Read(buf)
		if err != nil {
			select {
			case <-done:
				return
			default:
			}
			// The server's port may refuse our first reports before it
			// opens; a connected UDP socket then reports ECONNREFUSED.
			if errors.Is(err, syscall.ECONNREFUSED) {
				l.refused.Add(1)
				continue
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			l.err.Store(err.Error())
			return
		}
		pkt := buf[:n]
		if n >= 2 && pkt[1] >= 192 && pkt[1] <= 223 { // RTCP
			l.rtcpIn.Add(1)
			continue
		}
		plain, err := l.rx.DecryptRTP(nil, pkt, &h)
		if err != nil {
			l.bad.Add(1)
			continue
		}
		l.packets.Add(1)
		l.bytes.Add(int64(n))
		if l.onPacket != nil {
			l.onPacket(&h, plain[h.MarshalSize():])
		}
	}
}

func (l *mediaLeg) close() { l.conn.Close() }
