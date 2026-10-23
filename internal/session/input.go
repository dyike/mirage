package session

import (
	"image"
	"sync"
)

// inputTarget is implemented by each remote desktop protocol. Coordinates
// and scroll deltas are in remote pixels; keyboard symbols are X keysyms.
type inputTarget interface {
	KeyEvent(keysym uint32, down bool) error
	PointerEvent(buttons uint8, x, y int) error
	Scroll(x, y int, dx, dy float64) error
	CutText(text string) error
	SmoothScroll() bool
}

// Input writes input events from its own goroutine, so a stalled
// network never blocks the UI thread. Consecutive pointer moves collapse
// into the latest position.
type Input struct {
	c    inputTarget
	mu   sync.Mutex
	cond *sync.Cond
	q    []inputEvent
	done bool
}

type inputEvent struct {
	isScroll       bool
	deltaX, deltaY float32 // scroll, in pixels of the remote picture
	isKey          bool
	isText         bool
	text           string
	move           bool
	sym            uint32
	down           bool
	buttons        uint8
	pos            image.Point
}

func newInput(c inputTarget) *Input {
	s := &Input{c: c}
	s.cond = sync.NewCond(&s.mu)
	go s.run()
	return s
}

func (s *Input) push(e inputEvent) {
	s.mu.Lock()
	if n := len(s.q); e.move && n > 0 && s.q[n-1].move {
		s.q[n-1] = e
	} else if n > 0 && e.isScroll && s.q[n-1].isScroll {
		// Scrolling faster than the network takes adds up into one event.
		s.q[n-1].deltaX += e.deltaX
		s.q[n-1].deltaY += e.deltaY
		s.q[n-1].pos = e.pos
	} else {
		s.q = append(s.q, e)
	}
	s.mu.Unlock()
	s.cond.Signal()
}

func (s *Input) Pointer(buttons uint8, pos image.Point, move bool) {
	s.push(inputEvent{buttons: buttons, pos: pos, move: move})
}

func (s *Input) Scroll(pos image.Point, deltaX, deltaY float32) {
	s.push(inputEvent{isScroll: true, pos: pos, deltaX: deltaX, deltaY: deltaY})
}

func (s *Input) Key(sym uint32, down bool) {
	s.push(inputEvent{isKey: true, sym: sym, down: down})
}

func (s *Input) CutText(text string) {
	s.push(inputEvent{isText: true, text: text})
}

func (s *Input) Close() {
	s.mu.Lock()
	s.done = true
	s.mu.Unlock()
	s.cond.Signal()
}

func (s *Input) run() {
	var batch []inputEvent
	for {
		s.mu.Lock()
		for len(s.q) == 0 && !s.done {
			s.cond.Wait()
		}
		if s.done {
			s.mu.Unlock()
			return
		}
		batch, s.q = s.q, batch[:0]
		s.mu.Unlock()
		for _, e := range batch {
			var err error
			switch {
			case e.isScroll:
				err = s.c.Scroll(e.pos.X, e.pos.Y, float64(e.deltaX), float64(e.deltaY))
			case e.isText:
				err = s.c.CutText(e.text)
			case e.isKey:
				err = s.c.KeyEvent(e.sym, e.down)
			default:
				err = s.c.PointerEvent(e.buttons, e.pos.X, e.pos.Y)
			}
			if err != nil {
				// The reader goroutine reports the broken connection.
				break
			}
		}
	}
}

func (s *Input) SmoothScroll() bool { return s.c.SmoothScroll() }
