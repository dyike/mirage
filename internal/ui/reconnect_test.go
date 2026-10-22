package ui

import (
	"testing"
	"time"
)

func TestReconnectDelayBacksOff(t *testing.T) {
	want := []time.Duration{0, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}
	for i, w := range want {
		if d := reconnectDelay(i + 1); d != w {
			t.Fatalf("attempt %d: %v, want %v", i+1, d, w)
		}
	}
}

func TestNewConnectionCancelsPendingReconnect(t *testing.T) {
	a := testApp(t)
	fired := false
	a.pending = &reconnect{timer: time.AfterFunc(time.Hour, func() { fired = true })}
	a.cancelReconnect()
	if a.pending != nil || fired {
		t.Fatal("reconnect not cancelled")
	}
}
