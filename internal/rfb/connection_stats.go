package rfb

import (
	"time"

	"github.com/dyike/mirage/internal/netstats"
)

// Encoding reports the last successfully decoded picture encoding. CopyRect
// and cursor/resize messages do not replace the primary picture encoding.
func (c *Client) Encoding() string {
	switch c.encoding.Load() {
	case int64(EncRaw) + 1:
		return "Raw"
	case int64(EncTight) + 1:
		return "Tight"
	case int64(EncZRLE) + 1:
		return "ZRLE"
	case int64(EncAppleRGB555) + 1:
		return "Apple RGB555"
	}
	return ""
}

func (c *Client) NetworkRTT() (time.Duration, bool) { return netstats.RTT(c.conn) }

// VideoFrames counts complete access units accepted by the video decoder,
// before Android may coalesce decoded output while converting/rendering it.
func (c *Client) VideoFrames() (int64, bool) {
	m := c.media.Load()
	if m == nil || m.decoder.Load() == nil {
		return 0, false
	}
	return m.submitted.Load(), true
}
