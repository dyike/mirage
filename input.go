package main

import (
	"image"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"

	"github.com/dyike/mirage/rfb"
)

// inputSender writes input events from its own goroutine, so a stalled
// network never blocks the UI thread. Consecutive pointer moves collapse
// into the latest position.
type inputSender struct {
	c    *rfb.Client
	mu   sync.Mutex
	cond *sync.Cond
	q    []inputEvent
	done bool
}

type inputEvent struct {
	isScroll bool
	delta    f32.Point // scroll, in pixels of the remote picture
	isKey    bool
	isText   bool
	text     string
	move     bool
	sym      uint32
	down     bool
	buttons  uint8
	pos      image.Point
}

func newInputSender(c *rfb.Client) *inputSender {
	s := &inputSender{c: c}
	s.cond = sync.NewCond(&s.mu)
	go s.run()
	return s
}

func (s *inputSender) push(e inputEvent) {
	s.mu.Lock()
	if n := len(s.q); e.move && n > 0 && s.q[n-1].move {
		s.q[n-1] = e
	} else if n > 0 && e.isScroll && s.q[n-1].isScroll {
		// Scrolling faster than the network takes adds up into one event.
		s.q[n-1].delta = s.q[n-1].delta.Add(e.delta)
		s.q[n-1].pos = e.pos
	} else {
		s.q = append(s.q, e)
	}
	s.mu.Unlock()
	s.cond.Signal()
}

func (s *inputSender) pointer(buttons uint8, pos image.Point, move bool) {
	s.push(inputEvent{buttons: buttons, pos: pos, move: move})
}

func (s *inputSender) scroll(pos image.Point, d f32.Point) {
	s.push(inputEvent{isScroll: true, pos: pos, delta: d})
}

func (s *inputSender) key(sym uint32, down bool) {
	s.push(inputEvent{isKey: true, sym: sym, down: down})
}

func (s *inputSender) cutText(text string) {
	s.push(inputEvent{isText: true, text: text})
}

func (s *inputSender) close() {
	s.mu.Lock()
	s.done = true
	s.mu.Unlock()
	s.cond.Signal()
}

func (s *inputSender) run() {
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
				err = s.c.Scroll(e.pos.X, e.pos.Y, float64(e.delta.X), float64(e.delta.Y))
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

// keyState maps Gio key events to keysyms and remembers what each pressed
// key sent, so the release matches even if Shift changed in between
// (Shift+1 presses "!", but the key may come up as "1").
type keyState struct {
	down map[key.Name]uint32
}

var namedKeys = map[key.Name]uint32{
	key.NameReturn:         rfb.XKReturn,
	key.NameEnter:          rfb.XKKPEnter,
	key.NameEscape:         rfb.XKEscape,
	key.NameTab:            rfb.XKTab,
	key.NameSpace:          ' ',
	key.NameDeleteBackward: rfb.XKBackSpace,
	key.NameDeleteForward:  rfb.XKDelete,
	key.NameLeftArrow:      rfb.XKLeft,
	key.NameRightArrow:     rfb.XKRight,
	key.NameUpArrow:        rfb.XKUp,
	key.NameDownArrow:      rfb.XKDown,
	key.NameHome:           rfb.XKHome,
	key.NameEnd:            rfb.XKEnd,
	key.NamePageUp:         rfb.XKPageUp,
	key.NamePageDown:       rfb.XKPageDown,
	key.NameShift:          rfb.XKShiftL,
	key.NameCtrl:           rfb.XKControlL,
	key.NameAlt:            rfb.XKAltL,
	// Command and the Windows key are both Super; macOS Screen Sharing
	// maps Super to ⌘, as noVNC relies on.
	key.NameCommand: rfb.XKSuperL,
	key.NameSuper:   rfb.XKSuperL,
}

func (k *keyState) keysym(ev key.Event, down bool) (uint32, bool) {
	if k.down == nil {
		k.down = map[key.Name]uint32{}
	}
	if !down {
		if sym, ok := k.down[ev.Name]; ok {
			delete(k.down, ev.Name)
			return sym, true
		}
	}
	sym, ok := namedKeys[ev.Name]
	if !ok {
		if n := string(ev.Name); strings.HasPrefix(n, "F") && len(n) > 1 {
			var f int
			for _, c := range n[1:] {
				if c < '0' || c > '9' {
					f = 0
					break
				}
				f = f*10 + int(c-'0')
			}
			if f >= 1 && f <= 12 {
				sym, ok = rfb.XKF1+uint32(f-1), true
			}
		}
	}
	if !ok {
		r, size := utf8.DecodeRuneInString(string(ev.Name))
		if r == utf8.RuneError || size != len(ev.Name) {
			return 0, false
		}
		// Gio names letter keys in upper case; the keysym follows Shift.
		if !ev.Modifiers.Contain(key.ModShift) {
			r = unicode.ToLower(r)
		}
		sym, ok = rfb.RuneKeysym(r), true
	}
	if down {
		k.down[ev.Name] = sym
	}
	return sym, ok
}

func (k *keyState) releaseAll() []uint32 {
	var syms []uint32
	for name, sym := range k.down {
		syms = append(syms, sym)
		delete(k.down, name)
	}
	return syms
}
