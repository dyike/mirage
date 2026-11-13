package server

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/srtp/v3"
)

const ardMediaEncoding uint32 = 1010
const ardClock = 24000

type ardMedia struct {
	socket           *net.UDPConn
	offer            ardOffer
	tx, rx           *srtp.Context
	remoteIP         net.IP
	mu               sync.Mutex // address and receiver feedback; SRTP tx has only the capture writer
	remote           *net.UDPAddr
	lastFeedback     time.Time
	queueBaseline    time.Duration
	queueSeen        bool
	lastQueueLog     time.Time
	lastAdjust       time.Time
	lastLoss         time.Time
	bitrate, maximum int
	echo             uint32
	echoAt           time.Time
	keyframe         atomic.Bool
	closed           atomic.Bool
	done             chan struct{}
	codec            string
	ssrc             uint32
	sequence         uint16
	epoch            time.Time
	packets, octets  uint32
	lastReport       time.Time
	lastFrameReport  time.Time
	reportFrames     uint64
	reportMaxSend    time.Duration
	reportMaxBytes   int
	lastSlowFrame    time.Time
	lastKeyframe     time.Time
	payloader        rtp.Payloader
	pacer            videoPacer
	peakPacer        videoPacer
	wireMaximum      int
}

func (p *rfbPeer) openARDPort() (*net.UDPConn, error) {
	local, ok := p.conn.LocalAddr().(*net.TCPAddr)
	if !ok {
		return nil, errors.New("ARD media requires TCP addresses")
	}
	count := max(1, p.server.MaxClients)
	if p.server.MaxClients == 0 {
		count = 4
	}
	count = min(count, 64)
	var err error
	for i := 0; i < count; i++ {
		port := p.server.ARDUDPPort
		if port != 0 {
			port += i
		}
		var sock *net.UDPConn
		sock, err = net.ListenUDP("udp", &net.UDPAddr{IP: local.IP, Port: port, Zone: local.Zone})
		if err == nil {
			sock.SetReadBuffer(256 << 10)
			sock.SetWriteBuffer(64 << 10)
			return sock, nil
		}
	}
	return nil, err
}
func newARDMedia(socket *net.UDPConn, offer ardOffer, remote net.IP, maximum int) (*ardMedia, error) {
	tx, err := srtp.CreateContext(offer.sendKey[:32], offer.sendKey[32:], srtp.ProtectionProfileAes256CmHmacSha1_80)
	if err != nil {
		return nil, err
	}
	rx, err := srtp.CreateContext(offer.receiveKey[:32], offer.receiveKey[32:], srtp.ProtectionProfileAes256CmHmacSha1_80, srtp.SRTCPReplayProtection(128))
	if err != nil {
		return nil, err
	}
	if maximum <= 0 {
		maximum = 8000
	}
	wireMaximum := maximum
	if offer.bitrate > 0 {
		maximum = min(maximum, offer.bitrate)
	}
	var random [6]byte
	if _, err = rand.Read(random[:]); err != nil {
		return nil, err
	}
	// Start within both negotiated caps; a fixed 2 Mbit/s startup budget
	// can hold a 4K keyframe for hundreds of milliseconds. Receiver feedback
	// still reduces the encoder and wire rate when the path is congested.
	m := &ardMedia{socket: socket, offer: offer, tx: tx, rx: rx, remoteIP: remote, maximum: maximum, bitrate: maximum, codec: offer.codec, ssrc: networkOrder.Uint32(random[:]) | 1, sequence: networkOrder.Uint16(random[4:]), epoch: time.Now(), lastAdjust: time.Now(), lastLoss: time.Now(), done: make(chan struct{})}
	m.wireMaximum = wireMaximum
	m.pacer.burst = 500 * time.Millisecond
	m.peakPacer.burst = 5 * time.Millisecond
	clear(m.offer.sendKey[:])
	clear(m.offer.receiveKey[:])
	if offer.codec == "hevc" {
		m.payloader = &codecs.H265Payloader{}
	} else {
		m.payloader = &codecs.H264Payloader{}
	}
	go m.feedback()
	return m, nil
}
func (m *ardMedia) close() {
	if m != nil && !m.closed.Swap(true) {
		m.socket.Close()
		<-m.done
	}
}
func (m *ardMedia) rate() int { m.mu.Lock(); defer m.mu.Unlock(); return m.bitrate }
func (m *ardMedia) feedback() {
	defer close(m.done)
	buf := make([]byte, 2048)
	for {
		n, addr, err := m.socket.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if !addr.IP.Equal(m.remoteIP) || n < 12 || n == len(buf) {
			continue
		}
		plain, err := m.rx.DecryptRTCP(nil, buf[:n], nil)
		if err != nil {
			continue
		}
		// Validate the whole compound before learning a NAT mapping. Apple's FIR
		// is PT 192, unsupported by rtcp.Unmarshal, so split the bounded compound.
		packets, err := ardRTCPPackets(plain)
		if err != nil {
			continue
		}
		if len(packets) == 0 || len(packets[0]) < 8 || networkOrder.Uint32(packets[0][4:]) != m.offer.peerSSRC {
			continue
		}
		now := time.Now()
		m.mu.Lock()
		if m.remote != nil && m.remote.String() != addr.String() {
			m.mu.Unlock()
			continue
		}
		m.remote = addr
		m.lastFeedback = now
		for _, raw := range packets {
			switch raw[1] {
			case 192:
				m.keyframe.Store(true)
			case 206: // Standard PLI/FIR are harmless additions to legacy FIR.
				if raw[0]&31 == 1 || raw[0]&31 == 4 {
					m.keyframe.Store(true)
				}
			case 200, 201:
				pkts, err := rtcp.Unmarshal(raw)
				if err != nil {
					continue
				}
				for _, pkt := range pkts {
					var reports []rtcp.ReceptionReport
					switch v := pkt.(type) {
					case *rtcp.SenderReport:
						m.echo = uint32(v.NTPTime >> 16)
						m.echoAt = now
						reports = v.Reports
					case *rtcp.ReceiverReport:
						reports = v.Reports
					}
					for _, r := range reports {
						if r.SSRC == m.ssrc {
							m.adjust(now, r.FractionLost > 2, false)
						}
					}
				}
			case 204:
				m.observeRateControl(raw, now)
			}
		}
		m.mu.Unlock()
	}
}

// RCTL reports the longest loss burst, not a loss fraction. One missing
// datagram needs a keyframe, but is not evidence that bitrate exceeds capacity.
// RR provides interval loss rate; RCTL supplies bursts and queue growth.
func (m *ardMedia) observeRateControl(raw []byte, now time.Time) {
	if len(raw) != 32 || string(raw[8:12]) != "RCTL" {
		return
	}
	queue := time.Duration(networkOrder.Uint16(raw[26:])) * time.Second / 8192
	burst := networkOrder.Uint16(raw[28:]) >> 12
	// A persistent delay offset is not repeated evidence of growing queues.
	// Compare against the post-adjustment baseline so a stable receiver delay
	// cannot drive successive cuts down to the minimum bitrate.
	if !m.queueSeen || queue < m.queueBaseline {
		m.queueBaseline, m.queueSeen = queue, true
	}
	growing := queue > 80*time.Millisecond && queue-m.queueBaseline > 20*time.Millisecond
	previous := m.bitrate
	m.adjust(now, burst >= 3, growing)
	if previous != m.bitrate {
		m.queueBaseline = queue
	}
	if now.Sub(m.lastQueueLog) >= 10*time.Second {
		log.Printf("ARD receiver feedback: delay=%s baseline=%s burst-loss=%d growing=%t", queue.Round(time.Millisecond), m.queueBaseline.Round(time.Millisecond), burst, growing)
		m.lastQueueLog = now
	}
}
func ardRTCPPackets(b []byte) ([][]byte, error) {
	var out [][]byte
	for len(b) > 0 {
		if len(b) < 4 || b[0]>>6 != 2 {
			return nil, errors.New("invalid RTCP")
		}
		n := (int(networkOrder.Uint16(b[2:])) + 1) * 4
		if n < 8 || n > len(b) || len(out) >= 32 {
			return nil, errors.New("invalid RTCP length")
		}
		out = append(out, b[:n])
		b = b[n:]
	}
	return out, nil
}

// Authenticated receiver evidence, never a successful UDP Write, controls rate.
func (m *ardMedia) adjust(now time.Time, loss, queued bool) {
	if loss || queued {
		m.lastLoss = now
		if now.Sub(m.lastAdjust) >= time.Second {
			previous := m.bitrate
			m.bitrate = max(min(500, m.maximum), m.bitrate*2/3)
			if previous != m.bitrate {
				log.Printf("ARD rate reduced: %d -> %d kbit/s loss=%t queued=%t", previous, m.bitrate, loss, queued)
			}
			m.lastAdjust = now
		}
		return
	}
	if now.Sub(m.lastLoss) >= 10*time.Second && now.Sub(m.lastAdjust) >= 10*time.Second {
		m.bitrate = min(m.maximum, m.bitrate+max(100, m.bitrate/10))
		m.lastAdjust = now
	}
}
func ardNTP(t time.Time) uint64 {
	return uint64(t.Unix()+2208988800)<<32 | uint64(t.Nanosecond())<<32/1000000000
}
func (m *ardMedia) send(ctx context.Context, data []byte, first bool, forceKeyframe func() bool) error {
	if len(data) == 0 || len(data) > 32<<20 {
		return errors.New("invalid ARD video frame size")
	}
	m.mu.Lock()
	addr, last, rate, echo, echoAt := m.remote, m.lastFeedback, m.bitrate, m.echo, m.echoAt
	m.mu.Unlock()
	if m.closed.Load() {
		return renegotiate
	}
	if addr == nil || time.Since(last) > 3*time.Second {
		// Keep capture bounded while waiting for the existing client's first RR.
		timer := time.NewTimer(20 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
		m.keyframe.Store(true)
		return nil
	}
	if !first && m.keyframe.Load() && time.Since(m.lastKeyframe) >= 250*time.Millisecond {
		m.keyframe.Store(false)
		if forceKeyframe == nil || !forceKeyframe() {
			return renegotiate
		}
		m.lastKeyframe = time.Now()
		log.Printf("ARD requested an in-place keyframe; capture remains running")
	}
	if first {
		m.lastKeyframe = time.Now()
		m.keyframe.Store(false)
	}
	payloads := m.payloader.Payload(1150, data)
	if len(payloads) == 0 {
		return errors.New("empty ARD video access unit")
	}
	now := time.Now()
	timestamp := uint32(now.Sub(m.epoch) * ardClock / time.Second)
	if now.Sub(m.lastReport) >= time.Second {
		sr := &rtcp.SenderReport{SSRC: m.ssrc, NTPTime: ardNTP(now), RTPTime: timestamp, PacketCount: m.packets, OctetCount: m.octets}
		if echo != 0 {
			sr.Reports = []rtcp.ReceptionReport{{SSRC: m.offer.peerSSRC, LastSenderReport: echo, Delay: uint32(now.Sub(echoAt) * 65536 / time.Second)}}
		}
		raw, err := sr.Marshal()
		if err != nil {
			return err
		}
		packet, err := m.tx.EncryptRTCP(nil, raw, nil)
		if err != nil {
			return err
		}
		m.socket.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
		if _, err = m.socket.WriteToUDP(packet, addr); err != nil {
			return err
		}
		m.lastReport = now
	}
	started := time.Now()
	var paced time.Duration
	defer func() {
		elapsed := time.Since(started)
		if m.lastFrameReport.IsZero() {
			m.lastFrameReport = started
		}
		m.reportFrames++
		m.reportMaxSend = max(m.reportMaxSend, elapsed)
		m.reportMaxBytes = max(m.reportMaxBytes, len(data))
		if time.Since(m.lastFrameReport) >= 10*time.Second {
			log.Printf("ARD video window: frames=%d max-frame-bytes=%d max-send=%s rate=%d kbit/s", m.reportFrames, m.reportMaxBytes, m.reportMaxSend.Round(time.Millisecond), rate)
			m.lastFrameReport = time.Now()
			m.reportFrames, m.reportMaxBytes, m.reportMaxSend = 0, 0, 0
		}
		if elapsed >= 100*time.Millisecond && time.Since(m.lastSlowFrame) >= 2*time.Second {
			m.lastSlowFrame = time.Now()
			log.Printf("ARD slow frame: bytes=%d rate=%d kbit/s send=%s pacing=%s", len(data), rate, elapsed.Round(time.Millisecond), paced.Round(time.Millisecond))
		}
	}()
	// Complete the paced access unit at the negotiated bitrate. A slow frame
	// must not resize the desktop or force TCP fallback; context cancellation
	// and socket errors still interrupt delivery.
	for i, payload := range payloads {
		waited, err := m.pacer.wait(ctx, len(payload)+22, rate)
		paced += waited
		if err != nil {
			return err
		}
		// A bounded burst finishes large frames promptly without changing
		// the negotiated sustained budget. The second bucket caps wire peaks.
		if m.wireMaximum > 0 {
			waited, err = m.peakPacer.wait(ctx, len(payload)+22, min(m.wireMaximum, rate*4))
			paced += waited
			if err != nil {
				return err
			}
		}
		packet := rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 123, SequenceNumber: m.sequence, Timestamp: timestamp, SSRC: m.ssrc, Marker: i == len(payloads)-1}, Payload: payload}
		if m.codec == "hevc" {
			packet.PayloadType = 100
		}
		m.sequence++
		raw, err := packet.Marshal()
		if err != nil {
			return err
		}
		encrypted, err := m.tx.EncryptRTP(nil, raw, nil)
		if err != nil {
			return err
		}
		m.socket.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
		if _, err = m.socket.WriteToUDP(encrypted, addr); err != nil {
			return err
		}
		m.packets++
		m.octets += uint32(len(payload))
	}
	return nil
}
