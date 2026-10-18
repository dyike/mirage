package rfb

import (
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtp"

	"github.com/dyike/mirage/video"
)

// Client side of the high-performance mode's negotiation (see
// mediaoffer.go): ports in, offer out, answer or refusal in.

type mediaState struct {
	offer     *mediaOffer
	offered   bool
	portVideo uint16
	portAudio uint16
	video     *mediaLeg
	done      chan struct{}
	exited    chan struct{} // closed when the leg's reader returns
	units     atomic.Int64  // access units decoded
	once      sync.Once
	// closeDecoder ends the decoder; call after the leg stopped.
	closeDecoder func()
}

// mediaWait is how long the client waits for the first decoded picture
// before going back to RFB pictures.
const mediaWait = 8 * time.Second

// stopMedia ends the media stream. With resume, the client asks for RFB
// pictures again; Close passes false.
func (c *Client) stopMedia(why string, resume bool) {
	m := c.media.Load()
	if m == nil {
		return
	}
	m.once.Do(func() {
		c.trace("media stream stops: %s", why)
		if m.done != nil {
			close(m.done)
			m.video.close()
			<-m.exited
			if m.closeDecoder != nil {
				m.closeDecoder()
			}
		}
		if !resume {
			return
		}
		c.media.Store(nil)
		if err := c.setEncodings(append(c.appleEncs, appleMeta...)); err == nil {
			c.requestUpdate(false)
		}
	})
}

// openVideo starts receiving the video leg.
func (c *Client) openVideo(m *mediaState) error {
	local := c.conn.LocalAddr().(*net.TCPAddr).AddrPort().Addr().Unmap()
	remote := c.conn.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().Unmap()
	leg, err := openMediaLeg(local, remote, m.portVideo, m.offer.videoRecv[:], m.offer.videoSend[:], m.offer.videoSSRC)
	if err != nil {
		return err
	}
	m.video, m.done, m.exited = leg, make(chan struct{}), make(chan struct{})
	var (
		asm       *auAssembler
		dec       *video.Decoder
		lastAsk   time.Time
		decodeErr int
	)
	askKeyframe := func() {
		if time.Since(lastAsk) >= 250*time.Millisecond {
			lastAsk = time.Now()
			leg.requestKeyframe()
		}
	}
	leg.onPacket = func(h *rtp.Header, payload []byte) {
		if asm == nil {
			codec := video.HEVC
			switch h.PayloadType {
			case payloadHEVC:
			case payloadH264, 126:
				codec = video.H264
			default:
				return
			}
			d, err := video.NewDecoder(codec, c.showFrame)
			if err != nil {
				c.trace("media decoder: %v", err)
				return
			}
			asm, dec = &auAssembler{codec: codec}, d
			c.trace("media video codec %v", codec)
		}
		au, lost := asm.push(h, payload)
		if lost {
			asm.synced = false
			askKeyframe()
		}
		if au == nil {
			return
		}
		if !asm.synced && !isKeyframe(asm.codec, au) {
			askKeyframe()
			return
		}
		if err := dec.Decode(au); err != nil {
			decodeErr++
			if decodeErr <= 5 {
				c.trace("media decode: %v", err)
			}
			asm.synced = false
			askKeyframe()
			return
		}
		asm.synced = true
		if n := m.units.Add(1); n <= 3 {
			c.trace("media decoded access unit %d (%d NAL units)", n, len(au))
		}
	}
	m.closeDecoder = func() {
		if dec != nil {
			dec.Close()
		}
	}
	go func() {
		leg.run(m.done)
		close(m.exited)
	}()
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-m.done:
				return
			case <-t.C:
				c.trace("media video: %d packets, %d bytes, %d rtcp, %d undecryptable, %d refused, %d send errors, stopped: %v",
					leg.packets.Load(), leg.bytes.Load(), leg.rtcpIn.Load(), leg.bad.Load(), leg.refused.Load(), leg.sendErrs.Load(), leg.err.Load())
			}
		}
	}()
	return nil
}

// mediaReply handles a MediaStream pseudo-rectangle: a u16 length, then a
// message whose first u16 is its kind: 1 ports, 2 answer, 3 refusal.
func (c *Client) mediaReply() error {
	var n [2]byte
	if _, err := io.ReadFull(c.r, n[:]); err != nil {
		return err
	}
	body := make([]byte, be.Uint16(n[:]))
	if _, err := io.ReadFull(c.r, body); err != nil {
		return err
	}
	m := c.media.Load()
	if len(body) < 8 || m == nil {
		c.trace("media reply of %d bytes ignored", len(body))
		return nil
	}
	switch kind := be.Uint16(body); kind {
	case 1:
		if len(body) < 26 {
			return protoErr("media ports reply of %d bytes", len(body))
		}
		leg := func(off int) (uint16, uint32) { return be.Uint16(body[off:]), be.Uint32(body[off+2:]) }
		ap, af := leg(8)
		vp, vf := leg(14)
		v2p, v2f := leg(20)
		c.trace("media ports audio %d (%#x) video %d (%#x) video2 %d (%#x)", ap, af, vp, vf, v2p, v2f)
		m.portAudio, m.portVideo = ap, vp
		if m.offered {
			return nil
		}
		if err := c.openVideo(m); err != nil {
			go c.stopMedia("video leg: "+err.Error(), true)
			return nil
		}
		time.AfterFunc(mediaWait, func() {
			if m.units.Load() == 0 {
				c.stopMedia("no picture", true)
			}
		})
		m.offered = true
		msg := m.offer.message()
		c.trace("media offer mode %d, %d bytes", m.offer.mode, len(msg))
		c.wmu.Lock()
		defer c.wmu.Unlock()
		return c.send(msg)
	case 2:
		c.trace("media answer, %d bytes: % x", len(body), body[:min(len(body), 64)])
		if c.cfg.OnMediaAnswer != nil {
			c.cfg.OnMediaAnswer(body)
		}
	case 3:
		why := "refused"
		if len(body) >= 16 {
			why = fmt.Sprintf("refused: type %d sub-code %d", be.Uint32(body[8:]), be.Uint32(body[12:]))
		}
		go c.stopMedia(why, true)
	default:
		c.trace("media reply kind %d, %d bytes", kind, len(body))
	}
	return nil
}
