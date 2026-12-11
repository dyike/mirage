package rfb

import "math"

const msgAppleDisplayConfiguration = 0x1d

// UsesAppleVirtualDisplay reports the display mode negotiated in ServerInit.
func (c *Client) UsesAppleVirtualDisplay() bool {
	return c.cfg.DynamicResolution && c.apple && c.appleAccepts(msgAppleDisplayConfiguration)
}

// Apple accepts 1x or 2x modes. Keep the client's pixel dimensions, rounding
// down to whole Retina points, instead of applying RDP's fractional scaling.
func appleDesktopSize(w, h int, scale uint32) [3]uint32 {
	if w < 200 || h < 200 {
		return [3]uint32{}
	}
	density := uint32(1)
	if scale >= 200 {
		density = 2
	}
	return [3]uint32{uint32(min(w, 8192)) / density, uint32(min(h, 8192)) / density, density}
}

// Wire layout documented by open-screen-sharing's protocol research:
// https://github.com/nekohasekai/open-screen-sharing/blob/main/internal/rfb/messages.go
// Message 0x1d contains an 8-byte configuration header, a 156-byte display
// descriptor and one 28-byte mode. Dimensions in the mode include both
// backing pixels and logical points; descriptor bit 0 enables dynamic sizing.
func appleDesktopMessage(size [3]uint32, fps60 bool) []byte {
	const header, descriptor, mode = 8, 156, 28
	b := make([]byte, 4+header+descriptor+mode)
	b[0] = msgAppleDisplayConfiguration
	be.PutUint16(b[2:], uint16(len(b)-4))
	be.PutUint16(b[4:], 1) // version
	be.PutUint16(b[6:], 1) // display count
	d := b[4+header:]
	be.PutUint16(d, descriptor+mode)
	be.PutUint32(d[122:], 1) // dynamic resolution
	be.PutUint32(d[126:], 4) // virtual display
	be.PutUint32(d[130:], math.Float32bits(float32(size[0])*25.4/132))
	be.PutUint32(d[134:], math.Float32bits(float32(size[1])*25.4/132))
	// A stable square maximum accommodates rotation without recreating the
	// display. Bound it to the largest desktop this client requests.
	be.PutUint32(d[138:], 8192)
	be.PutUint32(d[142:], 8192)
	be.PutUint32(d[150:], 7)
	be.PutUint16(d[154:], 1) // mode count
	m := d[descriptor:]
	be.PutUint32(m, size[0]*size[2])
	be.PutUint32(m[4:], size[1]*size[2])
	be.PutUint32(m[8:], size[0])
	be.PutUint32(m[12:], size[1])
	fps := 30.0
	if fps60 {
		fps = 60
	}
	be.PutUint64(m[16:], math.Float64bits(fps))
	return b // SDR; reserved fields and HDR flag remain zero
}

// startAppleDesktop runs after encryption setup, before media negotiation.
// A view change queued during Dial wins over the original viewport.
func (c *Client) startAppleDesktop() error {
	if !c.UsesAppleVirtualDisplay() {
		return nil
	}
	c.resizeMu.Lock()
	defer c.resizeMu.Unlock()
	if c.pendingDesktop == [3]uint32{} {
		c.pendingDesktop = appleDesktopSize(c.cfg.DesktopSize.X, c.cfg.DesktopSize.Y, c.cfg.DesktopScale)
	}
	c.appleDesktopReady = true
	return c.flushAppleDesktopLocked()
}

func (c *Client) resizeAppleDesktop(w, h int, scale uint32) error {
	c.resizeMu.Lock()
	defer c.resizeMu.Unlock()
	c.pendingDesktop = appleDesktopSize(w, h, scale)
	return c.flushAppleDesktopLocked()
}

func (c *Client) flushAppleDesktop() error {
	c.resizeMu.Lock()
	defer c.resizeMu.Unlock()
	return c.flushAppleDesktopLocked()
}

func (c *Client) flushAppleDesktopLocked() error {
	want := c.pendingDesktop
	if !c.appleDesktopReady || want == [3]uint32{} || want == c.lastResize || c.closing.Load() {
		return nil
	}
	// Reconfiguring during an outstanding media offer can strand the video
	// sender. Coalesce window changes until its answer has arrived.
	m := c.media.Load()
	if m != nil && (!m.ready.Load() || m.restarting.Load()) {
		return nil
	}
	fps60 := true
	if m != nil {
		fps60 = m.offer.fps60
		m.ready.Store(false) // the display change triggers fresh media ports
	}
	c.wmu.Lock()
	err := c.send(appleDesktopMessage(want, fps60))
	c.wmu.Unlock()
	if err != nil {
		if m != nil {
			m.ready.Store(true)
		}
		return err
	}
	c.lastResize = want
	c.trace("adaptive Apple desktop %dx%d pixels, %dx%d points", want[0]*want[2], want[1]*want[2], want[0], want[1])
	return nil
}
