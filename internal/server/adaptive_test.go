package server

import (
	"testing"
	"time"
)

func TestAdaptiveRateBoundedAndHysteresis(t *testing.T) {
	r := newRateController(12000, 60)
	now := time.Unix(100, 0)
	for i := 0; i < 5; i++ {
		if r.observe(now, 200*time.Millisecond) {
			t.Fatal("reacted to too few stalled writes")
		}
	}
	if !r.observe(now, 200*time.Millisecond) || r.current != 9000 {
		t.Fatal("did not reduce bitrate")
	}
	for i := 0; i < 60; i++ {
		if r.observe(now.Add(time.Second), 200*time.Millisecond) {
			t.Fatal("rate oscillation")
		}
	}
	if !r.observe(now.Add(6*time.Second), 200*time.Millisecond) {
		t.Fatal("sustained congestion ignored")
	}
	for i := 0; i < 60*5; i++ {
		r.observe(now.Add(12*time.Second), time.Millisecond)
	}
	if r.current <= 6750 || r.current > r.maximum {
		t.Fatal("rate recovery out of bounds")
	}
}
