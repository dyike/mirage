package rdp

import (
	"errors"
	"net"
	"sync"
	"testing"
	"time"
)

type ackEvent struct {
	ack   frameAck
	depth uint64
	at    time.Time
}

func manualFrameControl(max int, send func(frameAck, uint64) error) *frameControl {
	f := &frameControl{maxPending: uint64(max), send: send, wake: make(chan struct{}, 1), stopCh: make(chan struct{}), done: make(chan struct{})}
	close(f.done) // deterministic queue tests drive flush explicitly, without a worker
	return f
}

func TestFrameACKChannelSuspension(t *testing.T) {
	var sent []ackEvent
	f := manualFrameControl(2, func(a frameAck, d uint64) error { sent = append(sent, ackEvent{ack: a, depth: d}); return nil })
	defer f.stop()
	f.suspend(true)
	for id := uint32(1); id <= 64; id++ {
		if err := f.acknowledge(id); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.acknowledge(65); err == nil {
		t.Fatal("suspended ACK budget not enforced")
	}
	if err := f.flush(true); err != nil || len(sent) != 0 {
		t.Fatal("ACK sent on suspended virtual channel", sent, err)
	}
	f.queuedBytes.Store(123)
	f.suspend(false)
	if err := f.flush(false); err != nil || len(sent) != 64 {
		t.Fatal(len(sent), err)
	}
	for i, e := range sent {
		if e.ack.frameID != uint32(i+1) || e.depth != 123 {
			t.Fatal(e)
		}
	}
}

func nextAck(t *testing.T, events <-chan ackEvent) ackEvent {
	t.Helper()
	select {
	case e := <-events:
		return e
	case <-time.After(2 * time.Second):
		t.Fatal("ACK worker did not progress")
		return ackEvent{}
	}
}

func TestFrameWatermarkCoalescingAndFIFOWrap(t *testing.T) {
	events := make(chan ackEvent, 8)
	f := newFrameControl(0, func(a frameAck, depth uint64) error { events <- ackEvent{a, depth, time.Now()}; return nil }, nil)
	c := &Client{frames: f}
	defer c.Close()
	for _, id := range []uint32{0xfffffffe, 0xffffffff, 0, 1} {
		f.submittedFrame()
		if err := f.acknowledge(id); err != nil {
			t.Fatal(err)
		}
	}
	first := nextAck(t, events)
	if first.ack != (frameAck{0xfffffffe, 1}) {
		t.Fatalf("first ACK %+v", first)
	}
	if got := c.FrameStats(); got.Submitted != 4 || got.Presented != 0 || got.Pending != 4 || got.Queued != 3 {
		t.Fatalf("before coalesced draw: %+v", got)
	}
	c.FramesPresented(5) // never acknowledge a not-yet-submitted picture
	if got := c.FrameStats(); got.InvalidPresentations != 1 || got.Presented != 0 {
		t.Fatalf("future watermark %+v", got)
	}
	f.queuedBytes.Store(37)
	c.FramesPresented(4) // one draw retires all superseded logical frames
	for i, id := range []uint32{0xffffffff, 0, 1} {
		e := nextAck(t, events)
		if e.ack != (frameAck{id, uint32(i + 2)}) || e.depth != 37 {
			t.Fatalf("FIFO ACK %d: %+v", i, e)
		}
	}
	c.FramesPresented(2)
	c.FramesPresented(4)
	if got := c.FrameStats(); got.Pending != 0 || got.Presented != 4 || got.Queued != 0 || got.InvalidPresentations != 1 {
		t.Fatalf("after draw: %+v", got)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	c.FramesPresented(6)
	f.submittedFrame()
	if got := c.FrameStats(); got.Submitted != 4 || got.Presented != 4 || got.InvalidPresentations != 1 {
		t.Fatalf("closed presentation changed state %+v", got)
	}
	if err := f.acknowledge(2); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("ACK after close: %v", err)
	}
}

func TestDeferredACKOverflowNeverDropsOrSortsFrames(t *testing.T) {
	var sent [128]frameAck
	n := 0
	f := manualFrameControl(1, func(a frameAck, _ uint64) error { sent[n] = a; n++; return nil })
	f.submittedFrame()
	for i := 0; i < 128; i++ {
		if err := f.acknowledge(uint32(1000 - i)); err != nil {
			t.Fatal(err)
		}
		if q := f.stats().Queued; q > maxDeferredAcks {
			t.Fatalf("unbounded queue: %d", q)
		}
	}
	if got := f.stats(); got.Queued != 64 || got.Overflows != 64 || n != 64 {
		t.Fatalf("overflow state %+v, writes %d", got, n)
	}
	f.presentedThrough(1)
	if err := f.flush(false); err != nil {
		t.Fatal(err)
	}
	if n != 128 {
		t.Fatalf("dropped ACKs: %d", n)
	}
	for i, a := range sent {
		if a != (frameAck{uint32(1000 - i), uint32(i + 1)}) {
			t.Fatalf("reordered ACK %d: %+v", i, a)
		}
	}
	f.stop()
}

func TestACKTimeoutOnlyReleasesOneAndRearmsAfterWrite(t *testing.T) {
	writes := 0
	f := manualFrameControl(1, func(frameAck, uint64) error { writes++; return nil })
	f.submittedFrame()
	for i := 0; i < 3; i++ {
		if err := f.acknowledge(uint32(i)); err != nil {
			t.Fatal(err)
		}
	}
	f.mu.Lock()
	f.deadline = time.Now().Add(-time.Hour)
	f.mu.Unlock()
	if err := f.flush(true); err != nil {
		t.Fatal(err)
	}
	if writes != 1 || f.stats().Queued != 2 || f.stats().Timeouts != 1 {
		t.Fatal("timeout drained more than the oldest ACK")
	}
	if err := f.flush(true); err != nil {
		t.Fatal(err)
	}
	if writes != 1 {
		t.Fatal("timeout did not rearm")
	}
	// Simulate a slow network write without a wall-clock sleep. The deadline
	// must be reset after send returns, rather than using its old pop time.
	f.send = func(frameAck, uint64) error {
		writes++
		f.mu.Lock()
		f.deadline = time.Now().Add(-time.Hour)
		f.mu.Unlock()
		return nil
	}
	f.mu.Lock()
	f.deadline = time.Now().Add(-time.Hour)
	f.mu.Unlock()
	if err := f.flush(true); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	deadline := f.deadline
	f.mu.Unlock()
	if !deadline.After(time.Now()) || writes != 2 {
		t.Fatal("write completion did not restart the next ACK timeout")
	}
	f.stop()
}

func TestACKWorkerTimerAndClose(t *testing.T) {
	events := make(chan ackEvent, 3)
	f := newFrameControl(1, func(a frameAck, d uint64) error { events <- ackEvent{a, d, time.Now()}; return nil }, nil)
	c := &Client{frames: f}
	defer c.Close()
	f.submittedFrame()
	start := time.Now()
	for i := 0; i < 3; i++ {
		if err := f.acknowledge(uint32(i)); err != nil {
			t.Fatal(err)
		}
	}
	a, b := nextAck(t, events), nextAck(t, events)
	if a.ack.frameID != 0 || b.ack.frameID != 1 || a.at.Sub(start) < frameAckDelay || b.at.Sub(a.at) < frameAckDelay {
		t.Fatalf("bad timeout cadence: %+v %+v", a, b)
	}
	c.Close()
	if f.stats().Queued != 0 {
		t.Fatal("closed worker retained deferred ACKs")
	}
	select {
	case e := <-events:
		t.Fatalf("ACK after close: %+v", e)
	default:
	}
}

func TestACKWriteFailureStopsAndReports(t *testing.T) {
	want := errors.New("socket failed")
	failures := make(chan error, 1)
	f := newFrameControl(1, func(frameAck, uint64) error { return want }, func(err error) { failures <- err })
	defer func() { f.stop(); <-f.done }()
	f.submittedFrame()
	if err := f.acknowledge(1); err != nil {
		t.Fatal(err)
	}
	f.presentedThrough(1)
	select {
	case got := <-failures:
		if !errors.Is(got, want) {
			t.Fatal(got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("lost ACK failure")
	}
	if f.stats().Queued != 0 || !f.closed.Load() {
		t.Fatal("failed worker kept running")
	}
}

func TestPresentationIsNonBlockingAndCloseReleasesACKWriter(t *testing.T) {
	started := make(chan struct{})
	var f *frameControl
	f = newFrameControl(1, func(frameAck, uint64) error { close(started); <-f.stopCh; return net.ErrClosed }, nil)
	c := &Client{frames: f}
	f.submittedFrame()
	f.acknowledge(1)
	c.FramesPresented(1)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("writer did not start")
	}
	done := make(chan struct{})
	go func() { c.FramesPresented(1); c.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("UI presentation/Close blocked behind ACK write")
	}
}

func TestConcurrentPresentationWatermarksNeverUnderflow(t *testing.T) {
	f := manualFrameControl(2, func(frameAck, uint64) error { return nil })
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10000 {
				f.presentedThrough(f.submitted.Load())
				if p := f.pending(); p > 40000 {
					t.Error("pending underflow")
					return
				}
			}
		}()
	}
	for range 40000 {
		f.submittedFrame()
	}
	wg.Wait()
	f.presentedThrough(40000)
	if f.pending() != 0 {
		t.Fatal("concurrent watermark did not converge")
	}
	f.stop()
}

func BenchmarkFrameACKScheduling(b *testing.B) {
	for _, mode := range []string{"immediate", "coalesced"} {
		b.Run(mode, func(b *testing.B) {
			f := manualFrameControl(2, func(frameAck, uint64) error { return nil })
			b.ReportAllocs()
			for b.Loop() {
				f.submittedFrame()
				if mode == "coalesced" {
					f.submittedFrame()
					f.submittedFrame()
				}
				if err := f.acknowledge(1); err != nil {
					b.Fatal(err)
				}
				f.presentedThrough(f.submitted.Load())
				if err := f.flush(false); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
