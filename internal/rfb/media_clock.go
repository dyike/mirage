package rfb

import "time"

// RTP timestamps alone have a random origin. Only an RTCP sender report
// associates that source's media clock with a remote wall-clock time.
type mediaClock struct {
	rtp  uint32
	wall time.Time
	at   time.Time
}

func (c *mediaClock) report(ntp uint64, rtp uint32, now time.Time) {
	if ntp == 0 {
		*c = mediaClock{}
		return
	}
	wall := time.Unix(int64(ntp>>32)-2208988800, int64(uint64(uint32(ntp))*1_000_000_000>>32)).UTC()
	// Some senders use uptime, rather than UTC. That cannot be compared
	// with the viewer's clock. Do not rebase it using packet arrival time.
	if delta := now.Sub(wall); delta < -time.Minute || delta > time.Minute {
		*c = mediaClock{}
		return
	}
	if !c.at.IsZero() {
		drift := wall.Sub(c.wall) - now.Sub(c.at)
		if drift < -250*time.Millisecond || drift > 250*time.Millisecond {
			*c = mediaClock{}
			return
		}
	}
	c.rtp, c.wall, c.at = rtp, wall, now
}

func (c *mediaClock) source(ts uint32, now time.Time) time.Time {
	if c.at.IsZero() || now.Sub(c.at) < 0 || now.Sub(c.at) > 10*time.Second {
		return time.Time{}
	}
	// Signed subtraction handles RTP wrap and pictures preceding the report.
	delta := time.Duration(int64(int32(ts-c.rtp))) * time.Second / videoClock
	if delta < -10*time.Second || delta > 10*time.Second {
		return time.Time{}
	}
	return c.wall.Add(delta)
}

func (l *mediaLeg) sourceTime(ssrc, ts uint32, now time.Time) time.Time {
	l.statsMu.Lock()
	defer l.statsMu.Unlock()
	if source := l.sources[ssrc]; source != nil {
		return source.clock.source(ts, now)
	}
	return time.Time{}
}
