package app

import "sync"

type keyboardCapture struct {
	mu     sync.Mutex
	active bool
	update func(bool)
	start  func(func(uint32, bool))
}

func (capture *keyboardCapture) setActive(active bool) {
	capture.mu.Lock()
	defer capture.mu.Unlock()
	if capture.active == active {
		return
	}
	capture.active = active
	if capture.update != nil {
		capture.update(active)
	}
}

func (capture *keyboardCapture) isActive() bool {
	capture.mu.Lock()
	defer capture.mu.Unlock()
	return capture.active
}
