package server

import "time"

// rateController reacts to sustained socket backpressure, not individual large
// keyframes. Changes are separated by five seconds and bounded by configuration.
type rateController struct {
	maximum, current, fps int
	slow, fast            int
	changed               time.Time
}

func newRateController(bitrate, fps int) *rateController {
	if bitrate <= 0 {
		bitrate = 12000
	}
	if fps <= 0 {
		fps = 60
	}
	return &rateController{maximum: bitrate, current: bitrate, fps: fps}
}
func (r *rateController) observe(now time.Time, writeTime time.Duration) bool {
	budget := time.Second / time.Duration(r.fps)
	if writeTime > max(50*time.Millisecond, 2*budget) {
		r.slow++
		r.fast = 0
	} else if writeTime < budget/2 {
		r.fast++
		r.slow = 0
	} else {
		r.fast = 0
		r.slow = 0
	}
	if now.Sub(r.changed) < 5*time.Second {
		return false
	}
	next := r.current
	if r.slow >= 6 {
		next = max(min(1000, r.maximum), r.current*3/4)
	} else if r.fast >= r.fps*5 && r.current < r.maximum {
		next = min(r.maximum, r.current+max(250, r.current/10))
	}
	if next == r.current {
		return false
	}
	r.current = next
	r.changed = now
	r.slow = 0
	r.fast = 0
	return true
}
