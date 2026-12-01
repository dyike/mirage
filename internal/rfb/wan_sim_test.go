package rfb

import (
	"net"
	"slices"
	"testing"
	"time"

	"github.com/pion/rtp"
)

func TestCrossProvinceWANRTTDetectionAndBitrateStart(t *testing.T) {
	loopback := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 5900}
	wanAddr := &net.TCPAddr{IP: net.IPv4(203, 0, 113, 10), Port: 5900}

	// Over Tailscale, Surge, or SSH port-forwarding to another province, the peer
	// IP may look local, but 45 ms RTT must classify the path as WAN.
	tunneled := &Client{conn: remoteConn{remote: loopback}, dialRTT: 45 * time.Millisecond}
	if tunneled.onLocalNetwork() {
		t.Fatal("45 ms tunneled link was misclassified as local LAN")
	}

	// High-RTT cross-province link (80 ms) must start Mac/Mirage high-performance
	// media at 1.8 Mbps (not 3 Mbps or 40-60 Mbps Nearby) and be able to step down
	// to 350 kbps under severe congestion.
	crossProvince := &Client{conn: remoteConn{remote: wanAddr}, dialRTT: 80 * time.Millisecond}
	offer := crossProvince.firstMediaOffer()
	if offer.mode != negotiatorRemoteDesktop || offer.maxBitrate != 1_800_000 {
		t.Fatalf("cross-province offer = mode %d cap %d, want remoteDesktop 1800000", offer.mode, offer.maxBitrate)
	}
	cap := offer.maxBitrate
	for next := lowerBitrate(cap); next > 0; next = lowerBitrate(cap) {
		cap = next
	}
	if cap != 350_000 {
		t.Fatalf("lowest WAN bitrate rung = %d, want 350000", cap)
	}
}

func TestCrossProvinceWANReorderBufferTolerates55msJitter(t *testing.T) {
	// Simulate a 40-packet IDR keyframe where packet #10 arrives 55 ms late
	// (typical cross-province 4G/5G or cross-ISP jitter).
	runSim := func(delay time.Duration) (emitted []uint16, lost int64) {
		b := reorderBuffer{delay: delay}
		t0 := time.Now()
		emit := func(h *rtp.Header, _ []byte) { emitted = append(emitted, h.SequenceNumber) }
		for seq := uint16(1); seq <= 9; seq++ {
			b.push(&rtp.Header{SequenceNumber: seq}, nil, t0, emit)
		}
		// Packets 11..30 arrive on time; packet 10 is delayed by 55 ms.
		for seq := uint16(11); seq <= 30; seq++ {
			b.push(&rtp.Header{SequenceNumber: seq}, nil, t0.Add(time.Duration(seq-10)*time.Millisecond), emit)
		}
		// Simulate socket read-deadline wakeup at t0 + 40ms (past LAN 30ms, before WAN 80ms).
		b.expire(t0.Add(40*time.Millisecond), emit)
		// Packet 10 finally arrives at t0 + 55ms, followed by 31..40.
		b.push(&rtp.Header{SequenceNumber: 10}, nil, t0.Add(55*time.Millisecond), emit)
		for seq := uint16(31); seq <= 40; seq++ {
			b.push(&rtp.Header{SequenceNumber: seq}, nil, t0.Add(60*time.Millisecond), emit)
		}
		return emitted, b.lost
	}

	// Old LAN 30ms window drops packet #10 and destroys the keyframe.
	_, lanLost := runSim(reorderDelay)
	if lanLost == 0 {
		t.Fatal("expected 30 ms LAN reorder window to drop a 55 ms delayed packet")
	}

	// New WAN 80ms window absorbs the 55 ms jitter with zero loss and exact order.
	wanSeqs, wanLost := runSim(wanReorderDelay)
	if wanLost != 0 || len(wanSeqs) != 40 {
		t.Fatalf("WAN 80 ms reorder buffer lost packets under 55 ms jitter: lost=%d emitted=%d", wanLost, len(wanSeqs))
	}
	for i, seq := range wanSeqs {
		if seq != uint16(i+1) {
			t.Fatalf("out-of-order emission at %d: got %d", i, seq)
		}
	}
}

func TestCrossProvinceWANVNCNegotiatesCompactJPEGAndLowInFlight(t *testing.T) {
	gotEncs := make(chan []int32, 1)
	gotInFlight := make(chan int, 1)
	cfg := Config{
		Network:   NetworkRemote,
		Encodings: []int32{EncH264, EncTight, EncPseudoJPEGQuality7, EncZRLE},
	}
	c, err := pipe(t, cfg, func(s *fakeServer) {
		s.write([]byte("RFB 003.008\n"))
		s.read(12)
		s.write([]byte{1, SecNone})
		s.read(1)
		s.write(u32(0))
		// Handshake: ClientInit -> ServerInit -> SetPixelFormat -> SetEncodings.
		s.read(1)
		s.write(u16(4), u16(4), make([]byte, 16), u32(0))
		s.read(20) // SetPixelFormat
		hdr := s.read(4)
		n := int(be.Uint16(hdr[2:4]))
		raw := s.read(n * 4)
		encs := make([]int32, n)
		for i := range n {
			encs[i] = int32(be.Uint32(raw[i*4:]))
		}
		gotEncs <- encs
		// Count initial FramebufferUpdateRequest messages sent on start().
		s.conn.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
		count := 0
		buf := make([]byte, 10)
		for {
			if _, err := s.conn.Read(buf); err != nil {
				break
			}
			if buf[0] == 3 {
				count++
			}
		}
		gotInFlight <- count
	})
	if err != nil {
		t.Fatal(err)
	}
	encs := <-gotEncs
	if !slices.Contains(encs, EncPseudoJPEGQuality4) || slices.Contains(encs, EncPseudoJPEGQuality7) {
		t.Fatalf("WAN VNC did not downgrade Tight JPEG quality to 4: %v", encs)
	}
	go c.Run()
	if inFlight := <-gotInFlight; inFlight != 2 {
		t.Fatalf("WAN VNC initial InFlight = %d, want 2", inFlight)
	}
}
