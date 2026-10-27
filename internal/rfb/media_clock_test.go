package rfb

import (
	"testing"
	"time"
)

func TestMediaClockUsesSenderTimeAndRTPWrap(t *testing.T) {
	wall := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	arrival := wall.Add(40 * time.Millisecond)
	var c mediaClock
	if !c.source(12, arrival).IsZero() {
		t.Fatal("RTP alone invented an absolute source time")
	}
	rtp := uint32(0xffffff00)
	c.report(ntp64(wall), rtp, arrival)
	if got := c.source(rtp+120, arrival); got != wall.Add(5*time.Millisecond) {
		t.Fatal("used report arrival instead of sender time", got)
	}
	wrapped := uint32(uint64(rtp) + videoClock)
	if got := c.source(wrapped, arrival.Add(time.Second)); got != wall.Add(time.Second) {
		t.Fatal("RTP wrap changed the source epoch", got)
	}
	if !c.source(wrapped, arrival.Add(11*time.Second)).IsZero() {
		t.Fatal("stale sender report remained usable")
	}
	c.report(ntp64(wall.Add(2*time.Second)), wrapped, arrival.Add(time.Second))
	if !c.source(wrapped, arrival.Add(time.Second)).IsZero() {
		t.Fatal("sender clock jump remained usable")
	}
	c.report(ntp64(time.Unix(100, 0)), 1, arrival)
	if !c.source(1, arrival).IsZero() {
		t.Fatal("sender uptime was treated as UTC")
	}
}
