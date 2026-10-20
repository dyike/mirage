package rfb

import "sync/atomic"

// Off the local network RFB pictures cost what the link carries: a Mac with
// a 5K display and a second one sends 28 million pixels a full picture.
// When RFB pictures are the stream there, the client asks the server to
// scale by half and to show the main display alone, unless the viewer
// chose a scale or a display. Through a 4 Mbit/s link that cut the first
// picture from 0.24 MB in 1.4 s to 0.06 MB in 0.1 s.
type rfbEconomy struct {
	on        atomic.Bool // applied for this session
	picked    atomic.Bool // the viewer chose a display
	mainShown atomic.Bool
}

// economizeRFB applies the economy once, for a session showing RFB
// pictures off the local network.
func (c *Client) economizeRFB() {
	if !c.apple || c.onLocalNetwork() || c.economy.on.Swap(true) {
		return
	}
	if c.cfg.AppleScale == 0 {
		c.trace("server off the local network: half scale")
		if err := c.appleScale(0.5); err != nil {
			return
		}
	}
	if l := c.layout.Load(); l != nil {
		c.showMainDisplay(l)
	}
}

// showMainDisplay selects the main display of a layout showing several,
// once, under the economy.
func (c *Client) showMainDisplay(l *DisplayLayout) {
	if !c.economy.on.Load() || c.economy.picked.Load() || l.Current != AllDisplays || len(l.Displays) < 2 {
		return
	}
	for _, d := range l.Displays {
		if d.Main && c.economy.mainShown.CompareAndSwap(false, true) {
			c.trace("server off the local network: main display %d alone", d.ID)
			c.selectDisplay(d.ID)
			return
		}
	}
}
