package server

import (
	"context"
	"testing"
	"time"
)

func TestVideoPacerBoundsBurstAndHonorsChanges(t *testing.T) {
	var p videoPacer
	now := time.Unix(100, 0)
	if d := p.delay(now, 12500, 2000); d != 0 {
		t.Fatal(d)
	}
	if d := p.delay(now, 12500, 2000); d != 50*time.Millisecond {
		t.Fatal(d)
	}
	if d := p.delay(now, 125000, 2000); d != 550*time.Millisecond {
		t.Fatal(d)
	}
	if d := p.delay(now.Add(time.Second), 12500, 1000); d != 50*time.Millisecond {
		t.Fatal(d)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.wait(ctx, 1<<20, 1000); err != context.Canceled {
		t.Fatal("pacer did not cancel", err)
	}
}
func TestVideoPacerSustainedRate(t *testing.T) {
	var p videoPacer
	start := time.Unix(100, 0)
	now := start
	for i := 0; i < 100; i++ {
		now = now.Add(p.delay(now, 16000, 2000))
	}
	elapsed := now.Sub(start)
	// 1.6MB at 2Mbit/s takes 6.4s, less only the initial 50ms credit.
	if elapsed < 6350*time.Millisecond || elapsed > 6400*time.Millisecond {
		t.Fatalf("wire budget not honored: %s", elapsed)
	}
}
