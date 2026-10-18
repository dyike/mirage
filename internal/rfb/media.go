package rfb

import (
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtp"

	"github.com/dyike/mirage/internal/audio"
	"github.com/dyike/mirage/internal/video"
)

// Client side of the high-performance mode's negotiation (see
// mediaoffer.go): ports in, offer out, answer or refusal in.

type mediaState struct {
	offer                    *mediaOffer
	offered                  bool
	portVideo                uint16
	portAudio                uint16
	video                    *mediaLeg
	audio                    *mediaLeg // nil without sound
	audioOn                  bool      // the server enabled its audio port
	done                     chan struct{}
	exited                   chan struct{} // closed when the leg's reader returns
	units                    atomic.Int64  // access units decoded
	audioPackets, audioBytes atomic.Int64
	player                   atomic.Pointer[audio.Player]
	once                     sync.Once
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
		c.updateMediaDiagnostics(func(d *MediaDiagnostics) { d.State = "Stopped: " + why })
		c.publishMediaDiagnostics(true)
		if m.done != nil {
			close(m.done)
			m.video.close()
			if m.audio != nil {
				m.audio.close()
			}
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
	c.updateMediaDiagnostics(func(d *MediaDiagnostics) { d.State = "Receiving video" })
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
				c.updateMediaDiagnostics(func(d *MediaDiagnostics) { d.VideoError = err.Error() })
				return
			}
			d.SetCPUFrames(c.cfg.OnVideoFrame == nil)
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
			c.updateMediaDiagnostics(func(d *MediaDiagnostics) { d.VideoError = err.Error() })
			decodeErr++
			if decodeErr <= 5 {
				c.trace("media decode: %v", err)
			}
			asm.synced = false
			askKeyframe()
			return
		}
		asm.synced = true
		leg.arrived.Store(true)
		if n := m.units.Add(1); n <= 3 {
			status := dec.Status()
			c.updateMediaDiagnostics(func(d *MediaDiagnostics) { d.Video = status; d.State = "Video active" })
			c.trace("media decoded access unit %d (%d NAL units)", n, len(au))
		}
		// Parameter sets may reconfigure the decoder later in the session.
		if m.units.Load()%120 == 0 {
			status := dec.Status()
			c.updateMediaDiagnostics(func(d *MediaDiagnostics) { d.Video = status })
		}
	}
	m.closeDecoder = func() {
		if dec != nil {
			dec.Close()
		}
	}
	audioExited := make(chan struct{})
	close(audioExited)
	if m.audioOn && !c.cfg.NoAudio {
		if a, err := c.openAudio(m, local, remote); err != nil {
			c.trace("media audio: %v", err)
			c.updateMediaDiagnostics(func(d *MediaDiagnostics) { d.AudioState = "Initialization failed"; d.AudioError = err.Error() })
		} else {
			audioExited = a
		}
	}
	go func() {
		leg.run(m.done)
		<-audioExited
		close(m.exited)
	}()
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		ticks := 0
		for {
			select {
			case <-m.done:
				return
			case <-t.C:
				ticks++
				var playback audio.PlaybackStatus
				if player := m.player.Load(); player != nil {
					playback = player.Status()
				}
				var output audio.OutputStatus
				if c.cfg.Diagnostics {
					output = audio.CurrentOutput()
				}
				c.updateMediaDiagnostics(func(d *MediaDiagnostics) {
					d.VideoUnits, d.VideoPackets, d.VideoBad = m.units.Load(), leg.packets.Load(), leg.bad.Load()
					d.AudioPackets, d.AudioBytes = m.audioPackets.Load(), m.audioBytes.Load()
					d.Playback, d.Output = playback, output
					if m.audio != nil {
						d.AudioUDP, d.AudioBad = m.audio.packets.Load(), m.audio.bad.Load()
					}
				})
				c.publishMediaDiagnostics(ticks == 1 || ticks%5 == 0)
				c.trace("media video: %d packets, %d bytes, %d rtcp, %d undecryptable, %d refused, %d send errors, stopped: %v",
					leg.packets.Load(), leg.bytes.Load(), leg.rtcpIn.Load(), leg.bad.Load(), leg.refused.Load(), leg.sendErrs.Load(), leg.err.Load())
			}
		}
	}()
	return nil
}

// openAudio starts the audio leg: AAC-ELD, 48 kHz stereo, 480-sample
// packets, played by AudioQueue. It returns a channel closed when the leg's
// reader and the player are done.
func (c *Client) openAudio(m *mediaState, local, remote netip.Addr) (chan struct{}, error) {
	leg, err := openMediaLeg(local, remote, m.portAudio, m.offer.audioRecv[:], m.offer.audioSend[:], m.offer.audioSSRC)
	if err != nil {
		return nil, err
	}
	var player *audio.Player
	if !c.cfg.MuteAudio {
		player, err = audio.NewAACELD(audio.Format{SampleRate: 48000, Channels: 2, FramesPerPacket: 480,
			Cookie: audio.AACELDCookie(audio.RemoteDesktopELD)})
		if err != nil {
			leg.close()
			return nil, err
		}
	}
	m.audio = leg
	m.player.Store(player)
	c.updateMediaDiagnostics(func(d *MediaDiagnostics) { d.AudioState = "Waiting for packets" })
	var seen int
	leg.onPacket = func(h *rtp.Header, p []byte) {
		if h.PayloadType != payloadAudio {
			return
		}
		count := m.audioPackets.Add(1)
		m.audioBytes.Add(int64(len(p)))
		if count == 1 {
			c.updateMediaDiagnostics(func(d *MediaDiagnostics) { d.AudioState = "Receiving AAC-ELD" })
		}
		if seen < 3 {
			seen++
			c.trace("media audio rtp seq=%d ts=%d len=%d head % x", h.SequenceNumber, h.Timestamp, len(p), p[:min(len(p), 8)])
		}
		// An RFC 3640 AU header section (16 bits of headers: a 13-bit size
		// and a 3-bit index) precedes the frame in our own uplink format;
		// strip it when the size matches.
		if len(p) > 4 && be.Uint16(p) == 16 && int(be.Uint16(p[2:])>>3) == len(p)-4 {
			p = p[4:]
		}
		if player != nil {
			if err := player.Push(p); err != nil {
				c.updateMediaDiagnostics(func(d *MediaDiagnostics) { d.AudioError = err.Error() })
			}
		}
	}
	exited := make(chan struct{})
	go func() {
		leg.run(m.done)
		if player != nil {
			player.Close()
		}
		close(exited)
	}()
	return exited, nil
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
		m.audioOn = af&1 != 0 && ap != 0
		c.updateMediaDiagnostics(func(d *MediaDiagnostics) {
			d.AudioEnabled, d.AudioPort = m.audioOn, ap
			d.AudioState = "Not offered by server"
			if m.audioOn {
				d.AudioState = "Offered by server"
			}
			if c.cfg.NoAudio {
				d.AudioState = "Disabled by client"
			}
			if c.cfg.MuteAudio {
				d.AudioState = "Muted by client"
			}
		})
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
		if a, err := parseMediaAnswer(body); err != nil {
			c.trace("media answer: %v", err)
		} else {
			// LTRP acknowledgments only apply when frames come in several
			// bands; this offer asks for one.
			c.trace("media answer: video %dx%d, %d band(s), LTRP %v, SSRC %#x", a.width, a.height, a.tiles, a.ltrp, a.ssrc)
		}
		if c.cfg.OnMediaAnswer != nil {
			c.cfg.OnMediaAnswer(body)
		}
	case 3:
		why := "refused"
		if len(body) >= 16 {
			why = fmt.Sprintf("refused: type %d sub-code %d", be.Uint32(body[8:]), be.Uint32(body[12:]))
			if be.Uint32(body[8:]) == 1 && be.Uint32(body[12:]) == 1 {
				why += " (busy: another viewer has the media stream)"
			}
		}
		go c.stopMedia(why, true)
	default:
		c.trace("media reply kind %d, %d bytes", kind, len(body))
	}
	return nil
}
