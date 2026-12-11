package rfb

import (
	"image"
	"io"
)

// DesktopScreen is a standard RFB screen in framebuffer coordinates.
// IDs and flags are opaque; neither implies Apple's display selection support.
type DesktopScreen struct {
	ID     uint32
	Bounds image.Rectangle
	Flags  uint32
}

type DesktopLayout struct {
	Size              image.Point
	Screens           []DesktopScreen
	DynamicResolution bool
}

// Resize requests a dynamic desktop resolution and HiDPI scale (percent, e.g.
// 100, 150, 200; 0 keeps server default) when the server confirmed dynamic
// resolution capability.
func (c *Client) Resize(w, h int, scale uint32) error {
	if !c.cfg.DynamicResolution || w < 200 || h < 200 {
		return nil
	}
	if c.UsesAppleVirtualDisplay() {
		return c.resizeAppleDesktop(w, h, scale)
	}
	if !c.dynamicResolution.Load() {
		return nil
	}
	w = max(200, min(8192, w)) &^ 1
	h = max(200, min(8192, h)) &^ 1
	want := [3]uint32{uint32(w), uint32(h), scale}
	c.resizeMu.Lock()
	defer c.resizeMu.Unlock()
	if c.lastResize == want {
		return nil
	}
	l := c.standardLayout.Load()
	var screenID uint32 = 1
	if l != nil && len(l.Screens) > 0 {
		screenID = l.Screens[0].ID
	}
	var msg [24]byte
	msg[0] = 251 // SetDesktopSize
	be.PutUint16(msg[2:], uint16(w))
	be.PutUint16(msg[4:], uint16(h))
	msg[6] = 1 // one screen
	be.PutUint32(msg[8:], screenID)
	be.PutUint16(msg[12:], 0)
	be.PutUint16(msg[14:], 0)
	be.PutUint16(msg[16:], uint16(w))
	be.PutUint16(msg[18:], uint16(h))
	be.PutUint32(msg[20:], scale)
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if err := c.send(msg[:]); err != nil {
		return err
	}
	c.lastResize = want
	return nil
}

// Desktop returns a snapshot of the last accepted ExtendedDesktopSize layout.
// A nil result means the server has not provided this extension.
func (c *Client) Desktop() *DesktopLayout {
	l := c.standardLayout.Load()
	if l == nil {
		return nil
	}
	copy := *l
	copy.Screens = append([]DesktopScreen(nil), l.Screens...)
	return &copy
}

func (c *Client) readExtendedDesktopSize(r image.Rectangle) error {
	var h [4]byte
	if _, err := io.ReadFull(c.r, h[:]); err != nil {
		return err
	}
	l := &DesktopLayout{Size: r.Size(), Screens: make([]DesktopScreen, int(h[0])), DynamicResolution: c.dynamicResolution.Load()}
	for i := range l.Screens {
		var b [16]byte
		if _, err := io.ReadFull(c.r, b[:]); err != nil {
			return err
		}
		x, y := int(be.Uint16(b[4:])), int(be.Uint16(b[6:]))
		w, h := int(be.Uint16(b[8:])), int(be.Uint16(b[10:]))
		l.Screens[i] = DesktopScreen{ID: be.Uint32(b[:]), Bounds: image.Rect(x, y, x+w, y+h), Flags: be.Uint32(b[12:])}
	}
	// Rejected requests still carry a payload, but its contents are undefined.
	if r.Min.X == 1 && r.Min.Y != 0 {
		return nil
	}
	c.standardLayout.Store(l)
	if c.cfg.OnDesktop != nil {
		c.cfg.OnDesktop(*c.Desktop())
	}
	c.trace("RFB desktop version=%s name=%q size=%v screens=%+v", c.Version, c.Name, l.Size, l.Screens)
	return nil
}
