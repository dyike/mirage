package nativefield

import (
	"github.com/dyike/keel/ui/core"
	"sync"
)

// UIKit delegates can fire while Gio is processing a frame on the driver
// thread. Post from a worker so invalidation cannot re-enter that frame.
// One queue preserves the order of focus, edits and submit callbacks.
type callbackQueue struct {
	mu      sync.Mutex
	pending []func()
	running bool
}

func (q *callbackQueue) post(fn func(), deliver func(func())) {
	q.mu.Lock()
	q.pending = append(q.pending, fn)
	start := !q.running
	q.running = true
	q.mu.Unlock()
	if start {
		go q.drain(deliver)
	}
}
func (q *callbackQueue) drain(deliver func(func())) {
	for {
		q.mu.Lock()
		if len(q.pending) == 0 {
			q.running = false
			q.mu.Unlock()
			return
		}
		batch := q.pending
		q.pending = nil
		q.mu.Unlock()
		for _, fn := range batch {
			deliver(fn)
		}
	}
}

var nativeCallbacks callbackQueue

func postNativeUpdate(fn func()) { nativeCallbacks.post(fn, core.Update) }
