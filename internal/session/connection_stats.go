package session

import (
	"fmt"
	"github.com/dyike/mirage/pkg/media/video"
	"time"

	"github.com/dyike/mirage/pkg/protocol/rdp"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// ConnectionStats contains only live connection metadata, never credentials.
type ConnectionStats struct {
	H264Requested                 bool
	Video                         video.DecoderStatus
	Protocol, Transport, Encoding string
	RTT                           time.Duration
	RTTSource                     string // empty means no measured RTT is available
	VideoFrames                   int64
	VideoFramesKnown              bool
}

func (c *Client) ConnectionStats() ConnectionStats {
	var stats ConnectionStats
	if c == nil {
		return stats
	}
	switch remote := c.client.(type) {
	case *rfb.Client:
		var major, minor int
		stats.Protocol = "RFB"
		if n, _ := fmt.Sscanf(remote.Version, "%d.%d", &major, &minor); n == 2 {
			stats.Protocol = fmt.Sprintf("RFB %d.%d", major, minor)
		}
		stats.Transport, stats.Encoding = "TCP", remote.Encoding()
		stats.Video = remote.VideoStatus()
		stats.H264Requested = remote.H264Requested()
		stats.VideoFrames, stats.VideoFramesKnown = remote.VideoFrames()
	case *rdp.Client:
		stats.Protocol, stats.Transport = "RDP", "TLS/TCP"
		stats.Encoding = remote.GraphicsStats().Encoding
	}
	if remote, ok := c.client.(interface{ NetworkRTT() (time.Duration, bool) }); ok {
		if rtt, known := remote.NetworkRTT(); known {
			stats.RTT, stats.RTTSource = rtt, "TCP"
		}
	}
	if stats.RTTSource == "" {
		if remote, ok := c.client.(*rdp.Client); ok {
			g := remote.GraphicsStats()
			if g.AverageRTT > 0 {
				stats.RTT, stats.RTTSource = time.Duration(g.AverageRTT)*time.Millisecond, "RDP average"
			}
		}
	}
	return stats
}
