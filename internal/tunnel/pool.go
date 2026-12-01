package tunnel

import (
	"context"
	"sync"
	"time"
)

// idleClose is how long an unused tunnel stays up, so a reconnect after a
// dropped session reuses it instead of handshaking again.
const idleClose = time.Minute

// Pool shares running tunnels between sessions.
type Pool struct {
	mu   sync.Mutex
	open map[string]*pooled // by Config.ID
}

type pooled struct {
	t           *Tunnel
	fingerprint string
	users       int
	idle        *time.Timer
}

// Acquire returns a running tunnel for cfg, starting one when none runs
// or cfg changed since. Call release once the session no longer uses it.
func (p *Pool) Acquire(ctx context.Context, cfg Config) (t *Tunnel, release func(), err error) {
	fingerprint := cfg.Fingerprint()
	p.mu.Lock()
	if p.open == nil {
		p.open = map[string]*pooled{}
	}
	e := p.open[cfg.ID]
	if e != nil && e.fingerprint != fingerprint && e.users == 0 {
		e.idle.Stop()
		e.t.Close()
		delete(p.open, cfg.ID)
		e = nil
	}
	if e != nil && e.fingerprint == fingerprint {
		if e.idle != nil {
			e.idle.Stop()
			e.idle = nil
		}
		e.users++
		p.mu.Unlock()
		return e.t, p.releaser(cfg.ID, e), nil
	}
	p.mu.Unlock()
	// A changed configuration still in use gets its own tunnel; the old one
	// closes when its last session ends.
	t, err = Start(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	e = &pooled{t: t, fingerprint: fingerprint, users: 1}
	p.mu.Lock()
	if old := p.open[cfg.ID]; old == nil || old.users == 0 {
		if old != nil {
			old.idle.Stop()
			old.t.Close()
		}
		p.open[cfg.ID] = e
	}
	p.mu.Unlock()
	return t, p.releaser(cfg.ID, e), nil
}

func (p *Pool) releaser(id string, e *pooled) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			e.users--
			if e.users > 0 {
				return
			}
			if p.open[id] != e {
				e.t.Close() // superseded by a newer configuration
				return
			}
			e.idle = time.AfterFunc(idleClose, func() {
				p.mu.Lock()
				defer p.mu.Unlock()
				if p.open[id] == e && e.users == 0 {
					delete(p.open, id)
					e.t.Close()
				}
			})
		})
	}
}

// Invalidate removes id from the pool so the next Acquire opens a fresh
// socket and re-resolves the peer endpoint (e.g. after Wi-Fi/5G roaming or
// a failed dial). Active sessions keep running until they release.
func (p *Pool) Invalidate(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.open[id]
	if e == nil {
		return
	}
	delete(p.open, id)
	if e.users == 0 {
		if e.idle != nil {
			e.idle.Stop()
		}
		e.t.Close()
	}
}

// Close shuts every tunnel down.
func (p *Pool) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, e := range p.open {
		if e.idle != nil {
			e.idle.Stop()
		}
		e.t.Close()
		delete(p.open, id)
	}
}
