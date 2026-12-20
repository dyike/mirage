package rdp

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"time"
)

// Dial probes native AVC support, establishes TLS/NLA and activates the RDP
// connection. Run must then be called exactly once.
func Dial(ctx context.Context, address string, cfg Config) (*Client, error) {
	if cfg.Trace != nil || cfg.Record != nil {
		return nil, errors.New("rdp: content trace/record format is not implemented")
	}
	if _, err := initialSize(cfg); err != nil {
		return nil, err
	}
	var avcUnavailable string
	if cfg.AVC {
		if err := probeAVC(); err != nil {
			cfg.AVC = false
			avcUnavailable = err.Error()
		}
	}
	tr, err := dialTransport(ctx, address, cfg)
	if err != nil {
		return nil, err
	}
	channels, err := tr.connectMCS(ctx, cfg)
	if err != nil {
		tr.conn.NetConn().Close()
		return nil, err
	}
	a, err := tr.activate(ctx, cfg, channels)
	if err != nil {
		tr.conn.NetConn().Close()
		return nil, err
	}
	// Retain no delegated password in the long-lived graphics configuration.
	cfg.Password = ""
	progress := newConnectionProgress(cfg, "client")
	c := newClient(tr, cfg, channels, a)
	c.avcUnavailable = avcUnavailable
	c.Name = address
	if err = c.classic.resize(a.demand.size.X, a.demand.size.Y); err != nil {
		c.Close()
		return nil, progress.finish(err)
	}
	if err = ctx.Err(); err != nil {
		c.Close()
		return nil, progress.finish(err)
	}
	progress.finish(nil)
	return c, nil
}

func newClient(tr *transport, cfg Config, channels mcsChannels, a *activation) *Client {
	c := &Client{transport: tr, cfg: cfg, channels: channels, activation: a, static: staticChannel{limit: 1600}, dvc: dvcManager{limit: maxGFXMessage}}
	c.clipboard.static.limit = maxClipboardMessage
	c.devices.static.limit = maxRDPDRMessage
	c.soundStatic.static.limit = maxAudioMessage
	c.dvc.audioOn = cfg.Audio
	onResize := cfg.OnResize
	cfg.OnResize = func(w, h int) {
		c.desktop.Store(uint64(uint32(w))<<32 | uint64(uint32(h)))
		if onResize != nil {
			onResize(w, h)
		}
	}
	c.cfg = cfg
	c.frames = newFrameControl(cfg.MaxPendingFrames, c.sendAck, c.fail)
	c.gfx = newGFXEngine(cfg, c.frames)
	c.gfx.refresh = c.refreshAfterReset
	c.classic = newClassicOutput(c.gfx)
	c.shareID.Store(a.demand.shareID)
	c.inputFlags.Store(uint32(a.demand.inputFlags))
	c.refreshRect.Store(a.demand.refreshRect)
	c.suppressOutput.Store(a.demand.suppressOutput)
	c.desktop.Store(uint64(uint32(a.demand.size.X))<<32 | uint64(uint32(a.demand.size.Y)))
	scale := cfg.DesktopScale
	if scale == 0 {
		scale = 100
	}
	c.wheelScale.Store(scale)
	// The connection already requested this layout; Resize skips repeats.
	c.display.sent = normalizeDisplay(a.demand.size.X, a.demand.size.Y, scale)
	c.active.Store(true)
	return c
}

func (c *Client) fail(err error) {
	c.mu.Lock()
	if c.failure == nil {
		c.failure = err
	}
	c.mu.Unlock()
	c.active.Store(false)
	if c.transport != nil {
		c.transport.conn.NetConn().Close()
	}
}

func (c *Client) emitDVC(data []byte) error {
	if c.static.suspended {
		if len(data) > 1600 || c.controlCount == len(c.controlQueue) {
			return &ProtocolError{"control-message budget exceeded while DRDYNVC is suspended"}
		}
		copy(c.controlQueue[c.controlCount][:], data)
		c.controlSizes[c.controlCount] = uint16(len(data))
		c.controlCount++
		return nil
	}
	return c.writeDVC(data)
}

// ACKs are deferred by frameControl during channel suspension, so their
// queueDepth is still sampled at the actual write, not at SUSPEND time.
func (c *Client) writeDVC(data []byte) error {
	return c.transport.writeVirtualChannel(c.channels, c.channels.drdynvc, data)
}

func (c *Client) sendAck(ack frameAck, depth uint64) error {
	id := c.gfxID.Load()
	if id == 0 {
		return errDVC
	}
	var storage [20]byte
	data := appendFrameAcknowledgement(storage[:0], ack.frameID, ack.decoded, depth)
	return c.sender.send(uint32(id-1), data, c.writeDVC)
}

func (c *Client) Run() (err error) {
	c.mu.Lock()
	diagnostics := c.cfg.ConnectionDiagnostics
	if c.closed || c.running || c.transport == nil {
		c.mu.Unlock()
		(&connectionProgress{enabled: diagnostics, stage: "run", started: time.Now()}).log("failed", net.ErrClosed)
		return net.ErrClosed
	}
	c.running = true
	c.mu.Unlock()
	started := time.Now()
	(&connectionProgress{enabled: diagnostics, stage: "run", started: started}).log("begin", nil)
	defer func() {
		c.Close()
		c.mu.Lock()
		c.cleanupOwned()
		c.running = false
		if c.failure != nil {
			err = c.failure
		}
		c.mu.Unlock()
		p := connectionProgress{enabled: diagnostics, stage: "run", started: started}
		if err != nil {
			p.log("failed", err)
		} else {
			p.log("ok", nil)
		}
	}()
	for i := range c.activation.early {
		e := &c.activation.early[i]
		if err = c.channelData(e.channel, e.data); err != nil {
			return err
		}
		e.data = nil
	}
	c.activation.early = nil
	for {
		p, e := c.transport.reader.next()
		if e != nil {
			return e
		}
		c.received.Add(int64(len(p.raw)))
		if p.fastPath {
			c.activation.autoDetect.received(len(p.payload))
			if err = c.fastPathData(p); err != nil {
				return err
			}
			continue
		}
		if len(p.payload) < 3 || !bytes.Equal(p.payload[:3], []byte{2, 0xf0, 0x80}) {
			return errMCS
		}
		m, e := parseMCSData(p.payload[3:])
		if e != nil {
			return e
		}
		if err = c.channelData(m.channel, m.payload); err != nil {
			return err
		}
	}
}

func (c *Client) fastPathData(p packet) error {
	defer c.publishGraphics()
	return c.fast.accept(p, c.classic.fast)
}

func (c *Client) channelData(channel uint16, data []byte) error {
	if channel == c.channels.message && channel != 0 {
		defer c.publishGraphics()
		response, err := c.activation.autoDetect.handle(data, time.Now())
		if err != nil {
			return err
		}
		if response != nil {
			return c.transport.writeData(c.channels, channel, response)
		}
		return nil
	}
	c.activation.autoDetect.received(len(data))
	if channel == 0 { // optional channels that are off have ID zero
		return &ProtocolError{"data received on an unjoined channel"}
	}
	switch channel {
	case c.channels.io:
		defer c.publishGraphics()
		return c.share(data)
	case c.channels.drdynvc:
		wasSuspended := c.static.suspended
		msg, complete, err := c.static.accept(data)
		if err == nil && wasSuspended != c.static.suspended {
			if c.static.suspended {
				c.frames.suspend(true)
				err = c.displaySuspend(true)
			} else {
				for i := 0; i < c.controlCount; i++ {
					if err = c.writeDVC(c.controlQueue[i][:c.controlSizes[i]]); err != nil {
						return err
					}
					clear(c.controlQueue[i][:])
					c.controlSizes[i] = 0
				}
				c.controlCount = 0
				c.frames.suspend(false)
				err = c.displaySuspend(false)
			}
		}
		if err != nil || !complete {
			return err
		}
		e, err := c.dvc.accept(msg)
		if err != nil {
			return err
		}
		if e.kind == dvcMessage || e.kind == dvcOpened || e.kind == dvcClosed {
			defer c.publishGraphics()
		}
		if e.kind == dvcClosed {
			// Serialize teardown with an ACK already in flight. Stale ACKs
			// must not be sent to a newly opened channel reusing the ID.
			c.frames.sendMu.Lock()
			c.gfxID.Store(0)
			c.frames.mu.Lock()
			clear(c.frames.queue[:])
			c.frames.head, c.frames.count = 0, 0
			c.frames.decoded.Store(0)
			c.frames.mu.Unlock()
			c.frames.sendMu.Unlock()
			c.gfx.close()
			c.gfx = newGFXEngine(c.cfg, c.frames)
			c.gfx.refresh = c.refreshAfterReset
			c.classic.g = c.gfx
			if err = c.classic.resize(c.activation.demand.size.X, c.activation.demand.size.Y); err != nil {
				return err
			}
		}
		if e.response != nil {
			if err = c.emitDVC(e.response); err != nil {
				return err
			}
		}
		switch e.kind {
		case dvcDisplayOpened, dvcDisplayMessage, dvcDisplayClosed:
			return c.displayEvent(e)
		case dvcAudioOpened, dvcAudioClosed:
			c.soundDVC = audioOutput{scratch: c.soundDVC.scratch[:0]}
		case dvcAudioMessage:
			return c.audioMessage(&c.soundDVC, e.data, c.sendSoundDVC)
		case dvcOpened:
			c.gfxID.Store(uint64(e.id) + 1)
			var caps [gfxCapsSize]byte
			return c.sender.send(e.id, appendGFXCapabilities(caps[:0], c.cfg.AVC), c.emitDVC)
		case dvcMessage:
			return c.gfx.receive(e.data)
		}
		return nil
	case c.channels.cliprdr:
		return c.clipboardData(data)
	case c.channels.rdpsnd:
		return c.rdpsndData(data)
	case c.channels.rdpdr:
		return c.rdpdrData(data)
	default:
		return &ProtocolError{"data received on an unjoined channel"}
	}
}

func (c *Client) share(data []byte) error {
	for len(data) > 0 {
		p, rest, err := nextShare(data)
		if err != nil {
			return err
		}
		data = rest
		switch p.typ {
		case 0:
			continue
		case 6:
			if len(p.body) < 6 || int(binary.LittleEndian.Uint16(p.body[4:])) != len(p.body)-6 {
				return errShare
			}
			c.active.Store(false) // Deactivate All: wait for a fresh Demand Active
			c.reactivating = false
		case 1:
			if c.active.Load() || c.reactivating {
				return &ProtocolError{"unexpected Demand Active in an active session"}
			}
			d, err := parseDemandActive(p.body)
			if err != nil {
				return err
			}
			if err = c.transport.sendActivation(c.cfg, c.channels, d); err != nil {
				return err
			}
			c.activation.demand = d
			c.reactivating = true
			c.activationFlags = 0
			c.shareID.Store(d.shareID)
			c.inputFlags.Store(uint32(d.inputFlags))
			c.refreshRect.Store(d.refreshRect)
			c.suppressOutput.Store(d.suppressOutput)
			if err = c.classic.resize(d.size.X, d.size.Y); err != nil {
				return err
			}
		case 7:
			typ, body, err := parseShareData(p, c.shareID.Load())
			if err != nil {
				return err
			}
			switch typ {
			case 2:
				if err = c.classic.slow(body); err != nil {
					return err
				}
			case 0x1b:
				if err = c.classic.pointer.slow(body); err != nil {
					return err
				}
			case 0x2f:
				if err = serverError(body); err != nil {
					return err
				}
			case 0x28:
				if len(body) != 8 || !c.reactivating || c.activationFlags != 7 {
					return errShare
				}
				c.reactivating = false
				c.outputMu.Lock()
				c.suppressed = false
				c.active.Store(true)
				c.outputMu.Unlock()
				if c.paused.Load() {
					go c.syncOutput()
				}
			case 0x1f:
				if len(body) != 4 || binary.LittleEndian.Uint16(body) != 1 {
					return errShare
				}
				if c.reactivating {
					c.activationFlags |= 1
				}
			case 0x14:
				if len(body) != 8 {
					return errShare
				}
				if c.reactivating {
					switch binary.LittleEndian.Uint16(body) {
					case 4:
						c.activationFlags |= 2
					case 2:
						c.activationFlags |= 4
					default:
						return errShare
					}
				}
			case 0x26: // Save Session Info: informational, contains server logon metadata
				if len(body) < 4 || binary.LittleEndian.Uint32(body) > 3 {
					return errShare
				}
			case 0x22: // Play Sound: beeps are disabled locally
				if len(body) != 8 {
					return errShare
				}
			case 0x25: // Shutdown Denied: session stays active
				if len(body) != 0 {
					return errShare
				}
			case 0x29, 0x36: // Keyboard LEDs / server status: no local hardware state to update
				if len(body) != 4 {
					return errShare
				}
			case 0x2d: // Oyayubi-specific keyboard IME status
				if len(body) != 10 {
					return errShare
				}
			case 0x37:
				if err = monitorLayout(body); err != nil {
					return err
				}
			default:
				return &ProtocolError{"unsupported server share-data PDU"}
			}
		default:
			return errShare
		}
	}
	return nil
}

func monitorLayout(data []byte) error {
	if len(data) < 4 {
		return errShare
	}
	le := binary.LittleEndian
	count := le.Uint32(data)
	if count < 1 || count > 16 || uint64(len(data)) != 4+uint64(count)*20 {
		return errShare
	}
	primary := 0
	for b := data[4:]; len(b) > 0; b = b[20:] {
		left, top, right, bottom := int64(int32(le.Uint32(b))), int64(int32(le.Uint32(b[4:]))), int64(int32(le.Uint32(b[8:]))), int64(int32(le.Uint32(b[12:])))
		if left > right || top > bottom || left < -32766 || top < -32766 || right > 32766 || bottom > 32766 {
			return errShare
		}
		if le.Uint32(b[16:])&1 != 0 {
			primary++
			if left != 0 || top != 0 {
				return errShare
			}
		}
	}
	if primary != 1 {
		return errShare
	}
	return nil
}

func (c *Client) writeInput(events []inputEvent) error {
	if !c.active.Load() {
		return errNotActive
	}
	if len(events) == 0 {
		return nil
	}
	var scratch [256]byte
	var data []byte
	var err error
	if c.inputFlags.Load()&0x28 != 0 {
		data, err = appendFastInput(scratch[:0], events)
		if err == nil {
			c.transport.writer.mu.Lock()
			err = c.transport.writeLocked(data)
			c.transport.writer.mu.Unlock()
		}
	} else {
		data, err = appendSlowInput(scratch[:0], c.shareID.Load(), c.channels.user, events)
		if err == nil {
			err = c.transport.writeData(c.channels, c.channels.io, data)
		}
	}
	if err != nil {
		c.fail(err)
	}
	return err
}

func (c *Client) KeyEvent(sym uint32, down bool) error {
	c.inputMu.Lock()
	defer c.inputMu.Unlock()
	var ev [4]inputEvent
	events, err := keyEvents(ev[:0], sym, down, c.inputFlags.Load()&0x10 != 0, c.shift != 0)
	if err != nil {
		return err
	}
	if err = c.writeInput(events); err == nil && (sym == 0xffe1 || sym == 0xffe2) {
		bit := uint8(1) << (sym - 0xffe1)
		if down {
			c.shift |= bit
		} else {
			c.shift &^= bit
		}
	}
	return err
}

func (c *Client) PointerEvent(buttons uint8, x, y int) error {
	c.inputMu.Lock()
	defer c.inputMu.Unlock()
	var ev [8]inputEvent
	events, err := pointerEvents(ev[:0], c.buttons, buttons, x, y, c.inputFlags.Load()&0x100 != 0)
	if err != nil {
		return err
	}
	if err = c.writeInput(events); err == nil {
		c.buttons = buttons
	}
	return err
}

// SmoothScroll: RDP wheel events carry fine rotations, so touch and
// trackpad scrolling follow the finger instead of jumping a notch at a time.
func (c *Client) SmoothScroll() bool { return true }

// Scroll scrolls by dx, dy remote pixels at (x, y); positive dy scrolls
// down, positive dx right. See wheelUnits for the conversion.
func (c *Client) Scroll(x, y int, dx, dy float64) error {
	c.inputMu.Lock()
	defer c.inputMu.Unlock()
	units := wheelUnits(&c.wheelRest, dx, dy, c.wheelScale.Load())
	var ev [15]inputEvent
	events := ev[:0]
	for axis, n := range units {
		if n == 0 || axis == 1 && c.inputFlags.Load()&0x100 == 0 {
			continue
		}
		events = wheelEvents(events, x, y, n, axis == 1)
	}
	if len(events) == 0 {
		return nil
	}
	return c.writeInput(events)
}
func (c *Client) ReceivedBytes() int64 { return c.received.Load() }
func (c *Client) SetServerScale(float64) error {
	return errors.New("rdp: dynamic server scaling is not implemented")
}
func (c *Client) SelectDisplay(uint32) error {
	return errors.New("rdp: monitor selection is not implemented")
}

// refreshAfterReset asks for a repaint, and so a new IDR picture, after a
// video decoder was replaced. Without Refresh Rect the decoder still waits
// for the server's next IDR picture.
func (c *Client) refreshAfterReset() { c.Refresh() }

func (c *Client) Refresh() error {
	if !c.active.Load() || !c.refreshRect.Load() {
		return errNotActive
	}
	size := c.desktop.Load()
	var body [12]byte
	body[0] = 1
	binary.LittleEndian.PutUint16(body[8:], uint16(uint32(size>>32)-1))
	binary.LittleEndian.PutUint16(body[10:], uint16(uint32(size)-1))
	var scratch [32]byte
	data := appendShareData(scratch[:0], c.shareID.Load(), c.channels.user, 0x21, body[:])
	return c.transport.writeData(c.channels, c.channels.io, data)
}

// SetPaused asks capable servers to stop sending screen updates. Never block
// the frame thread on a socket write. Rapid switches converge on the latest
// desired state even if the goroutines start out of order.
func (c *Client) SetPaused(paused bool) {
	if c.paused.Swap(paused) != paused && c.suppressOutput.Load() {
		go c.syncOutput()
	}
}

func (c *Client) syncOutput() {
	c.outputMu.Lock()
	defer c.outputMu.Unlock()
	pause := c.paused.Load()
	if !c.active.Load() || !c.suppressOutput.Load() || pause == c.suppressed {
		return
	}
	// MS-RDPBCGR 2.2.11.3.1: only ALLOW_DISPLAY_UPDATES carries a rectangle.
	var buf [12]byte
	body := buf[:4]
	if !pause {
		size := c.desktop.Load()
		body = buf[:]
		body[0] = 1
		binary.LittleEndian.PutUint16(body[8:], uint16(uint32(size>>32)-1))
		binary.LittleEndian.PutUint16(body[10:], uint16(uint32(size)-1))
	}
	var scratch [32]byte
	data := appendShareData(scratch[:0], c.shareID.Load(), c.channels.user, 0x23, body)
	if err := c.transport.writeData(c.channels, c.channels.io, data); err != nil {
		c.fail(err)
		return
	}
	c.suppressed = pause
}
