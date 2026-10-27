package rdp

import (
	"time"

	"github.com/dyike/mirage/internal/netstats"
)

func (c *Client) NetworkRTT() (time.Duration, bool) {
	if c.transport == nil {
		return 0, false
	}
	return netstats.RTT(c.transport.conn)
}
