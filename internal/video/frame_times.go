package video

import (
	"sync"
	"time"
)

// Keep timestamps by decoder token, rather than FIFO: codecs can reorder or
// discard pictures. The fixed window also bounds storage when output stalls.
type frameTimes struct {
	mu    sync.Mutex
	slots [256]struct {
		id uint64
		at time.Time
	}
}

func (f *frameTimes) put(id uint64, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.slots[id%uint64(len(f.slots))] = struct {
		id uint64
		at time.Time
	}{id, at}
}

func (f *frameTimes) take(id uint64) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := &f.slots[id%uint64(len(f.slots))]
	if s.id != id {
		return time.Time{}
	}
	at := s.at
	s.at = time.Time{}
	return at
}
