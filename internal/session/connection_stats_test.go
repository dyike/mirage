package session

import (
	"testing"
	"time"

	"github.com/dyike/mirage/pkg/protocol/rdp"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

type measuredRemote struct {
	testRemote
	rtt   time.Duration
	known bool
}

func (r *measuredRemote) NetworkRTT() (time.Duration, bool) { return r.rtt, r.known }

func TestConnectionStatsUseMeasuredRTT(t *testing.T) {
	r := &measuredRemote{rtt: 23 * time.Millisecond, known: true}
	c := &Client{client: r}
	if stats := c.ConnectionStats(); stats.RTT != r.rtt || stats.RTTSource != "TCP" {
		t.Fatal(stats)
	}
	r.known = false
	if stats := c.ConnectionStats(); stats.RTT != 0 || stats.RTTSource != "" {
		t.Fatal("missing sample retained a stale RTT", stats)
	}
}

func TestConnectionStatsDescribeNegotiatedProtocol(t *testing.T) {
	c := &Client{client: &rfb.Client{Version: "003.889"}}
	if stats := c.ConnectionStats(); stats.Protocol != "RFB 3.889" || stats.Transport != "TCP" || stats.Encoding != "" || stats.RTTSource != "" {
		t.Fatal(stats)
	}
	c.client = &rdp.Client{}
	if stats := c.ConnectionStats(); stats.Protocol != "RDP" || stats.Transport != "TLS/TCP" || stats.RTTSource != "" {
		t.Fatal(stats)
	}
	for _, empty := range []*Client{nil, {}} {
		if stats := empty.ConnectionStats(); stats != (ConnectionStats{}) {
			t.Fatal(stats)
		}
	}
}
