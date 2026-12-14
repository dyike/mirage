package rdp

import (
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxDeferredAcks = 64
	frameAckDelay   = 100 * time.Millisecond
)

type frameAck struct{ frameID, decoded uint32 }

// FrameStats distinguishes logical submissions from images actually consumed
// by the UI. These counters are independent of the protocol's byte queueDepth.
type FrameStats struct {
	Submitted, Presented, Pending             uint64
	Queued                                    int
	Timeouts, Overflows, InvalidPresentations uint64
}

type frameControl struct {
	submitted, presented         atomic.Uint64
	queuedBytes                  atomic.Uint64
	decoded                      atomic.Uint32
	closed                       atomic.Bool
	suspended                    atomic.Bool
	invalid, timeouts, overflows atomic.Uint64
	maxPending                   uint64
	wake                         chan struct{}
	stopCh, done                 chan struct{}

	mu          sync.Mutex
	queue       [maxDeferredAcks]frameAck
	head, count int
	deadline    time.Time
	// Dequeue and write form one transaction across the reader and worker.
	// Never hold mu while writing: UI notification is always non-blocking,
	// and the reader can keep queuing while a previous ACK is in flight.
	sendMu  sync.Mutex
	send    func(frameAck, uint64) error
	onError func(error)
}

func newFrameControl(maxPending int, send func(frameAck, uint64) error, onError func(error)) *frameControl {
	if maxPending <= 0 {
		maxPending = 2
	}
	f := &frameControl{maxPending: uint64(maxPending), send: send, onError: onError,
		wake: make(chan struct{}, 1), stopCh: make(chan struct{}), done: make(chan struct{})}
	go f.run()
	return f
}

// submittedFrame is called once at EndFrame, after all visible picture
// callbacks returned. Invisible EndFrames only call acknowledge.
func (f *frameControl) submittedFrame() {
	if !f.closed.Load() {
		f.submitted.Add(1)
	}
}

func (f *frameControl) pending() uint64 {
	// Read the watermark first. Both counters increase, so subtraction
	// cannot underflow if the UI advances between these two loads.
	p := f.presented.Load()
	return f.submitted.Load() - p
}

func (f *frameControl) presentedThrough(seq uint64) {
	if f.closed.Load() {
		return
	}
	if seq > f.submitted.Load() {
		f.invalid.Add(1)
		return
	}
	for old := f.presented.Load(); seq > old; old = f.presented.Load() {
		if f.closed.Load() {
			return
		}
		if f.presented.CompareAndSwap(old, seq) {
			f.notify()
			return
		}
	}
}

func (f *frameControl) notify() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

func (f *frameControl) suspend(value bool) {
	f.sendMu.Lock()
	f.suspended.Store(value)
	f.sendMu.Unlock()
	f.notify()
}

func (f *frameControl) pushLocked(ack frameAck, now time.Time) {
	if f.count == 0 {
		f.deadline = now.Add(frameAckDelay)
	}
	f.queue[(f.head+f.count)%maxDeferredAcks] = ack
	f.count++
}

func (f *frameControl) popLocked(now time.Time) frameAck {
	ack := f.queue[f.head]
	f.queue[f.head] = frameAck{}
	f.head = (f.head + 1) % maxDeferredAcks
	f.count--
	if f.count > 0 {
		f.deadline = now.Add(frameAckDelay)
	} else {
		f.deadline = time.Time{}
	}
	return ack
}

func (f *frameControl) deliver(ack frameAck) error {
	if f.closed.Load() {
		return net.ErrClosed
	}
	// Re-read at send time. A deferred ACK must not retain a stale byte
	// backlog from an earlier GFX decompression/dispatch block.
	if err := f.send(ack, f.queuedBytes.Load()); err != nil {
		f.stop()
		if f.onError != nil {
			f.onError(err)
		}
		return err
	}
	f.mu.Lock()
	if f.count > 0 {
		f.deadline = time.Now().Add(frameAckDelay)
	}
	f.mu.Unlock()
	return nil
}

func (f *frameControl) acknowledge(frameID uint32) error {
	if f.closed.Load() {
		return net.ErrClosed
	}
	ack := frameAck{frameID, f.decoded.Add(1)}
	f.mu.Lock()
	if f.closed.Load() {
		f.mu.Unlock()
		return net.ErrClosed
	}
	if f.suspended.Load() && f.count == maxDeferredAcks {
		f.mu.Unlock()
		return &ProtocolError{"acknowledgement budget exceeded while DRDYNVC is suspended"}
	}
	if f.count < maxDeferredAcks && (f.count > 0 || f.pending() >= f.maxPending || f.suspended.Load()) {
		f.pushLocked(ack, time.Now())
		f.mu.Unlock()
		f.notify()
		return nil
	}
	f.mu.Unlock()

	f.sendMu.Lock()
	defer f.sendMu.Unlock()
	f.mu.Lock()
	if f.closed.Load() {
		f.mu.Unlock()
		return net.ErrClosed
	}
	if f.count == 0 && f.pending() < f.maxPending && !f.suspended.Load() {
		f.mu.Unlock()
		return f.deliver(ack)
	}
	if f.count == maxDeferredAcks {
		oldest := f.popLocked(time.Now())
		f.overflows.Add(1)
		f.mu.Unlock()
		// An overflow falls back to a normal protocol write, rather than
		// dropping an ACK or retaining an unbounded queue. Socket I/O can
		// back up here; no UI callback or presentation wait is involved.
		if err := f.deliver(oldest); err != nil {
			return err
		}
		f.mu.Lock()
		if f.closed.Load() {
			f.mu.Unlock()
			return net.ErrClosed
		}
	}
	f.pushLocked(ack, time.Now())
	f.mu.Unlock()
	f.notify()
	return nil
}

func (f *frameControl) flush(timed bool) error {
	f.sendMu.Lock()
	defer f.sendMu.Unlock()
	f.mu.Lock()
	if f.closed.Load() || f.count == 0 || f.suspended.Load() {
		f.mu.Unlock()
		return nil
	}
	n := f.count
	if f.pending() >= f.maxPending {
		if !timed || time.Now().Before(f.deadline) {
			f.mu.Unlock()
			return nil
		}
		n = 1
	} else {
		timed = false
	}
	f.mu.Unlock()
	for range n {
		f.mu.Lock()
		if f.closed.Load() || f.count == 0 {
			f.mu.Unlock()
			return nil
		}
		ack := f.popLocked(time.Now())
		f.mu.Unlock()
		if err := f.deliver(ack); err != nil {
			return err
		}
		if timed {
			f.timeouts.Add(1)
		}
	}
	return nil
}

func (f *frameControl) run() {
	defer close(f.done)
	timer := time.NewTimer(frameAckDelay)
	timer.Stop()
	defer timer.Stop()
	for {
		if f.closed.Load() {
			return
		}
		if err := f.flush(false); err != nil {
			return
		}
		f.mu.Lock()
		count, deadline := f.count, f.deadline
		f.mu.Unlock()
		var tick <-chan time.Time
		if count > 0 && !f.suspended.Load() {
			timer.Reset(max(0, time.Until(deadline)))
			tick = timer.C
		}
		select {
		case <-f.stopCh:
			return
		case <-f.wake:
			timer.Stop()
		case <-tick:
			if err := f.flush(true); err != nil {
				return
			}
		}
	}
}

func (f *frameControl) stop() {
	if f.closed.Swap(true) {
		return
	}
	close(f.stopCh)
	f.mu.Lock()
	clear(f.queue[:])
	f.head, f.count, f.deadline = 0, 0, time.Time{}
	f.mu.Unlock()
}

func (f *frameControl) stats() FrameStats {
	p := f.presented.Load()
	s := f.submitted.Load()
	f.mu.Lock()
	q := f.count
	f.mu.Unlock()
	return FrameStats{s, p, s - p, q, f.timeouts.Load(), f.overflows.Load(), f.invalid.Load()}
}
