package server

import (
	"context"
	"time"
)

// Encoders may exceed requested bitrate on difficult frames. Pace the complete
// reference stream instead of dropping encoded pictures and corrupting decode.
// Only 50ms of burst credit is allowed; raw capture queues discard stale frames.
type videoPacer struct {
	next time.Time
	rate int
}

func (p *videoPacer) delay(now time.Time, bytes, rate int) time.Duration {
	if rate < 1 {
		return 0
	}
	if p.rate != rate {
		p.next = now
		p.rate = rate
	}
	if p.next.Before(now) {
		p.next = now
	}
	p.next = p.next.Add(time.Duration(int64(bytes) * 8 * int64(time.Millisecond) / int64(rate)))
	return max(0, p.next.Sub(now)-50*time.Millisecond)
}
func (p *videoPacer) wait(ctx context.Context, bytes, rate int) (time.Duration, error) {
	d := p.delay(time.Now(), bytes, rate)
	if d == 0 {
		return 0, ctx.Err()
	}
	start := time.Now()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return time.Since(start), ctx.Err()
	case <-timer.C:
		return time.Since(start), nil
	}
}
