package session

import (
	"image"
	"runtime"
	"sync"

	"github.com/dyike/mirage/internal/inputtrace"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"github.com/dyike/mirage/pkg/systemclipboard"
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
	c            inputTarget
	mu           sync.Mutex
	cond         *sync.Cond
	q            []inputEvent
	done         bool
	editRevision uint64

	clipboardRevision  func() (int, bool)
	remoteCopyRevision int
	remoteCopy         bool
	stopped            chan struct{}
	clipboard          clipboardState // clipboard worker; modifiers belong to input worker
	clipboardCond      *sync.Cond     // uses mu, like the input queue
	clipboardQueue     []*clipboardEvent
	onClipboardError   func(error)
}

type inputEvent struct {
	written        chan bool
	clip           *clipboardEvent
	localPaste     bool
	isScroll       bool
	deltaX, deltaY float32 // scroll, in pixels of the remote picture
	isKey          bool
	isText         bool
	text           string
	move           bool
	tracePointer   bool
	sym            uint32
	down           bool
	buttons        uint8
	pos            image.Point
}

func newInput(c inputTarget, clipboardError ...func(error)) *Input {
	s := &Input{c: c}
	if runtime.GOOS == "ios" {
		s.clipboardRevision = systemclipboard.Revision
	}
	if len(clipboardError) > 0 {
		s.onClipboardError = clipboardError[0]
	}
	s.cond = sync.NewCond(&s.mu)
	go s.run()
	return s
}

func (s *Input) push(e inputEvent) {
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return
	}
	if e.written == nil && !e.move && (e.clip == nil || e.clip.dictation != nil) {
		s.editRevision++
	}
	if n := len(s.q); e.move && n > 0 && s.q[n-1].move {
		s.q[n-1] = e
	} else if n > 0 && clipboardReadEvent(e) && clipboardReadEvent(s.q[n-1]) {
		// Repeated focus notifications need only one queued native read.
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

// EditRevision changes whenever queued input may move the caret or focus.
// Plain pointer motion and background clipboard synchronization don't count.
func (s *Input) EditRevision() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editRevision
}

func (s *Input) Pointer(buttons uint8, pos image.Point, move bool) {
	s.push(inputEvent{buttons: buttons, pos: pos, move: move})
}

// ControlPointer preserves the initial move and both click transitions.
func (s *Input) ControlPointer(buttons uint8, pos image.Point) {
	s.push(inputEvent{buttons: buttons, pos: pos, tracePointer: true})
}

func (s *Input) Scroll(pos image.Point, deltaX, deltaY float32) {
	s.push(inputEvent{isScroll: true, pos: pos, deltaX: deltaX, deltaY: deltaY})
}

func (s *Input) Key(sym uint32, down bool) {
	s.push(inputEvent{isKey: true, sym: sym, down: down})
}

// Keys enqueues a complete text commit under one lock. The sender can then
// write its presses, releases and modifiers together without waiting for more.
func (s *Input) Keys(keys []rfb.Key) {
	s.mu.Lock()
	if !s.done {
		s.editRevision++
		for _, key := range keys {
			s.q = append(s.q, inputEvent{isKey: true, sym: key.Keysym, down: key.Down})
		}
	}
	s.mu.Unlock()
	s.cond.Signal()
}

func (s *Input) CutText(text string) {
	s.push(inputEvent{isText: true, text: text})
}

// Written reports when all preceding input events have reached the
// protocol writer. Closing the session also cancels the waiting action.
func (s *Input) Written() <-chan bool {
	written := make(chan bool, 1)
	s.push(inputEvent{written: written})
	return written
}

func (s *Input) Close() {
	s.mu.Lock()
	if !s.done && s.stopped != nil {
		close(s.stopped)
	}
	s.done = true
	if s.clipboardCond != nil {
		s.clipboardCond.Signal()
	}
	s.mu.Unlock()
	s.cond.Signal()
}

func (s *Input) run() {
	s.mu.Lock()
	s.stopped = make(chan struct{})
	if s.done {
		close(s.stopped)
	}
	s.clipboardCond = sync.NewCond(&s.mu)
	s.mu.Unlock()
	go s.runClipboard()
	var batch []inputEvent
	failed := false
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
		for i := 0; i < len(batch); i++ {
			e := batch[i]
			var err error
			switch {
			case e.written != nil:
				e.written <- !failed
				continue
			case e.clip != nil:
				s.queueClipboard(e.clip)
				if e.clip.dictation != nil {
					select {
					case result := <-e.clip.paste:
						e.clip.complete(result)
					case <-s.stopped:
						return
					}
				}
				continue
			case e.isScroll:
				err = s.c.Scroll(e.pos.X, e.pos.Y, float64(e.deltaX), float64(e.deltaY))
			case e.isText:
				// Clipboard availability is independent of desktop input.
				// RDP can reject an offer while cliprdr is still negotiating;
				// keep the following click and key releases in this batch.
				// Transport failures are reported by the connection reader.
				s.c.CutText(e.text)
				continue
			case e.isKey:
				if s.isPaste(e) && !s.pasteRemoteCopy(e) {
					result := make(chan error, 1)
					s.queueClipboard(&clipboardEvent{paste: result})
					var err error
					select {
					case err = <-result:
					case <-s.stopped:
						return
					}
					if err != nil {
						if s.onClipboardError != nil {
							s.onClipboardError(err)
						}
						// Keep processing releases, but never paste stale remote
						// data after a failed local read or offer.
						continue
					}
				}
				var keys [128]rfb.Key
				n := 0
				for i < len(batch) && batch[i].isKey && n < len(keys) {
					if n > 0 && s.isPaste(batch[i]) {
						break
					}
					keys[n] = rfb.Key{Keysym: batch[i].sym, Down: batch[i].down}
					s.trackRemoteCopy(batch[i])
					s.trackClipboardModifier(batch[i])
					n++
					i++
				}
				i--
				if target, ok := s.c.(interface{ KeyEvents([]rfb.Key) error }); ok {
					err = target.KeyEvents(keys[:n])
				} else {
					// Protocols without a batch API retain their ordered key path.
					for _, key := range keys[:n] {
						if err = s.c.KeyEvent(key.Keysym, key.Down); err != nil {
							break
						}
					}
				}
			case e.tracePointer:
				target := e.pos
				if mapped, ok := s.c.(interface {
					PointerEventMapped(uint8, int, int, *image.Point) error
				}); ok {
					err = mapped.PointerEventMapped(e.buttons, e.pos.X, e.pos.Y, &target)
				} else {
					err = s.c.PointerEvent(e.buttons, e.pos.X, e.pos.Y)
				}
				inputtrace.Skydive("rfb.pointer frame=%v desktop=%v buttons=%#x write_ok=%t", e.pos, target, e.buttons, err == nil)
			default:
				err = s.c.PointerEvent(e.buttons, e.pos.X, e.pos.Y)
			}
			if err != nil {
				// Fail pending barriers too, including ones in the next batch.
				failed = true
				for _, pending := range batch[i+1:] {
					if pending.written != nil {
						pending.written <- false
					}
				}
				break
			}
		}
	}
}

func clipboardReadEvent(e inputEvent) bool {
	return e.clip != nil && e.clip.paste == nil && e.clip.content.MIME == "" && !e.clip.ignore && e.clip.retry == 0
}

func (s *Input) SmoothScroll() bool { return s.c.SmoothScroll() }

// PasteLocal explicitly offers the device clipboard even after a remote copy.
func (s *Input) PasteLocal() {
	s.Key(rfb.XKSuperL, true)
	s.push(inputEvent{isKey: true, sym: 'v', down: true, localPaste: true})
	s.Key('v', false)
	s.Key(rfb.XKSuperL, false)
}
