package ui

import (
	"image"
	"math"
	"time"
	"unicode"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/core"

	"github.com/dyike/mirage/internal/rfb"
)

// Touch input on iPad, and the keyboard pieces the session view drives.
//
// Trackpad mode moves a pointer of our own, like a laptop's trackpad: one
// finger moves it, a tap clicks, tap-then-hold drags, two fingers scroll and
// a two-finger tap is a right click. Direct mode acts where the finger is:
// tap clicks, a drag presses and drags, a long press is a right click, two
// fingers scroll. A mouse or trackpad connected to the iPad keeps the
// pointer path in screen.go.

type pointerMode int

const (
	modeTrackpad pointerMode = iota
	modeTouch
)

const (
	tapTime      = 250 * time.Millisecond
	doubleTap    = 300 * time.Millisecond
	longPress    = 500 * time.Millisecond
	trackpadGain = 1.6 // remote pixels per local pixel, before scaling
)

type finger struct{ start, last f32.Point }

type touchState struct {
	fingers       map[pointer.ID]finger
	most          int // fingers in this gesture
	moved         bool
	startAt       time.Time
	lastTapAt     time.Time
	dragging      bool      // left button held by the gesture
	cursor        f32.Point // trackpad pointer, remote pixels
	cursorSet     bool
	scrollFrom    f32.Point // two-finger centroid
	pinchDistance float32
	pinchZoom     float32
	pinchAnchor   f32.Point
	pinching      bool
}

func (s *screen) setMode(m pointerMode) {
	s.cancelTouch()
	s.mode = m
	s.pointerIn = m == modeTrackpad && s.touch.cursorSet
	s.showCursor()
}

func (s *screen) cancelTouch() {
	s.keyboardScroll.active = false
	if s.touch.dragging {
		s.input.Pointer(0, imagePt(ptOf(s.touch.cursor)), false)
	}
	s.touch.dragging = false
	s.touch.lastTapAt = time.Time{}
	clear(s.touch.fingers)
}

// setKeyboard shows or hides the on-screen keyboard at the next layout.
func (s *screen) setKeyboard(on bool) {
	if on != s.keyboard {
		s.cancelTouch()
	}
	if on && !s.keyboard && s.keyboardPanning {
		// Capture the unobscured viewport before UIKit's keyboard animation.
		// Keep it until the hide animation restores the full viewport too.
		if s.keyboardView == (image.Point{}) {
			s.keyboardView = s.viewSize
		}
		s.keyboardVisible = image.Point{}
		s.keyboardOffset = 0
	}
	s.keyboard, s.kbdPending = on, true
	s.refocusing = on
	if !on {
		s.releaseLatched()
	}
}

func (s *screen) focusKeyboard() {
	s.kbdPending, s.refocusing = true, true
}

// applyKeyboard runs in Layout, where commands can be executed.
func (s *screen) applyKeyboard(gtx core.C) {
	if !s.kbdPending || !gtx.Source.Enabled() {
		return
	}
	s.kbdPending = false
	gtx.Execute(key.FocusCmd{Tag: s})
	gtx.Execute(key.SoftKeyboardCmd{Show: s.keyboard})
}

func (s *screen) latched(sym uint32) bool { return s.latch[sym] }

// toggleLatch presses a modifier until the next key, or releases it.
func (s *screen) toggleLatch(sym uint32) {
	if s.latch == nil {
		s.latch = map[uint32]bool{}
	}
	if s.latch[sym] {
		delete(s.latch, sym)
		s.input.Key(sym, false)
		return
	}
	s.latch[sym] = true
	s.input.Key(sym, true)
}

func (s *screen) releaseLatched() {
	for sym := range s.latch {
		s.input.Key(sym, false)
	}
	clear(s.latch)
}

// tap presses and releases a key, then the latched modifiers.
func (s *screen) tap(sym uint32) {
	s.input.Key(sym, true)
	s.input.Key(sym, false)
	s.releaseLatched()
}

// shifted are the US-layout characters typed with Shift. Apple's key
// events carry key codes, so Shift must be held for them.
const shifted = `~!@#$%^&*()_+{}|:"<>?`

// typeText types text from the on-screen keyboard.
func (s *screen) typeText(text string) {
	for _, r := range text {
		switch r {
		case '\n', '\r':
			s.tap(rfb.XKReturn)
			continue
		case '\t':
			s.tap(rfb.XKTab)
			continue
		}
		shift := unicode.IsUpper(r) || r < 0x80 && containsRune(shifted, r)
		if shift && !s.latch[rfb.XKShiftL] {
			s.input.Key(rfb.XKShiftL, true)
		}
		sym := rfb.RuneKeysym(r)
		s.input.Key(sym, true)
		s.input.Key(sym, false)
		if shift && !s.latch[rfb.XKShiftL] {
			s.input.Key(rfb.XKShiftL, false)
		}
	}
	s.releaseLatched()
}

func containsRune(set string, r rune) bool {
	for _, c := range set {
		if c == r {
			return true
		}
	}
	return false
}

// localPoint maps remote pixels to widget coordinates.
func (s *screen) localPoint(p f32.Point) f32.Point { return s.origin.Add(p.Mul(s.scale)) }

func (s *screen) remoteF(p f32.Point) f32.Point {
	if s.scale == 0 {
		return f32.Point{}
	}
	return p.Sub(s.origin).Div(s.scale)
}

func (s *screen) clampRemote(p f32.Point) f32.Point {
	p.X = max(0, min(float32(s.uiW-1), p.X))
	p.Y = max(0, min(float32(s.uiH-1), p.Y))
	return p
}

func ptOf(p f32.Point) (int, int) { return int(p.X), int(p.Y) }

func imagePt(x, y int) image.Point { return image.Pt(x, y) }

// touchEvent handles a touch-screen pointer event.
func (s *screen) touchEvent(gtx core.C, ev pointer.Event) {
	t := &s.touch
	if t.fingers == nil {
		t.fingers = map[pointer.ID]finger{}
	}
	slop := float32(gtx.Dp(10))
	now := ev.Time
	if now == 0 {
		now = time.Duration(time.Now().UnixNano())
	}
	at := time.Unix(0, int64(now))
	switch ev.Kind {
	case pointer.Press:
		// el's background clears focus before our press reclaims it. The
		// transient FocusEvent must not cancel the gesture we just started.
		s.refocusing = s.keyboard
		gtx.Execute(key.FocusCmd{Tag: s})
		if len(t.fingers) == 0 {
			t.most, t.moved, t.startAt = 0, false, at
			t.pinching = false
			if !t.cursorSet {
				t.cursor, t.cursorSet = s.clampRemote(s.remoteF(ev.Position)), true
			}
			if s.mode == modeTrackpad && at.Sub(t.lastTapAt) < doubleTap && !s.keyboardViewportActive() {
				t.dragging = true // tap, then hold: drag
				x, y := ptOf(t.cursor)
				s.input.Pointer(rfb.ButtonLeft, imagePt(x, y), false)
			}
		}
		t.fingers[ev.PointerID] = finger{start: ev.Position, last: ev.Position}
		t.most = max(t.most, len(t.fingers))
		if len(t.fingers) == 2 {
			if t.dragging {
				s.input.Pointer(0, imagePt(ptOf(t.cursor)), false)
				t.dragging = false
			}
			t.lastTapAt = time.Time{}
			t.scrollFrom = s.centroid()
			t.pinchDistance = s.fingerDistance()
			t.pinchZoom = s.zoom
			if t.pinchZoom <= 0 {
				t.pinchZoom = 1
			}
			t.pinchAnchor = s.remoteF(t.scrollFrom)
		}
	case pointer.Drag:
		f, ok := t.fingers[ev.PointerID]
		if !ok {
			return
		}
		d := ev.Position.Sub(f.last)
		f.last = ev.Position
		t.fingers[ev.PointerID] = f
		if ev.Position.Sub(f.start).X*ev.Position.Sub(f.start).X+ev.Position.Sub(f.start).Y*ev.Position.Sub(f.start).Y > slop*slop {
			t.moved = true
		}
		switch len(t.fingers) {
		case 1:
			if !t.moved || t.most > 1 {
				return
			}
			if s.mode == modeTrackpad {
				t.cursor = s.clampRemote(t.cursor.Add(d.Mul(trackpadGain / max(s.scale, 0.01))))
			} else {
				if !t.dragging { // a drag starts where the finger went down
					t.dragging = true
					x, y := ptOf(s.clampRemote(s.remoteF(f.start)))
					s.input.Pointer(0, imagePt(x, y), true)
					s.input.Pointer(rfb.ButtonLeft, imagePt(x, y), false)
				}
				t.cursor = s.clampRemote(s.remoteF(ev.Position))
			}
			var b uint8
			if t.dragging {
				b = rfb.ButtonLeft
			}
			x, y := ptOf(t.cursor)
			s.input.Pointer(b, imagePt(x, y), true)
			s.showCursor()
		case 2:
			c := s.centroid()
			d := c.Sub(t.scrollFrom)
			t.scrollFrom = c
			if s.keyboardViewportActive() {
				// With the keyboard covering part of the desktop, two fingers
				// always move the local viewport, in either input mode. Do not
				// interpret sequential finger events as a pinch or remote wheel.
				t.moved = true
				s.keyboardOffset += d.Y
				s.transform(s.viewSize)
				return
			}
			if s.mode == modeTouch {
				distance := s.fingerDistance()
				if t.pinchDistance > 0 && float32(math.Abs(float64(distance-t.pinchDistance))) > slop {
					t.pinching = true
					t.moved = true
				}
				if t.pinching {
					s.zoom = max(0.5, min(4, t.pinchZoom*distance/t.pinchDistance))
					s.transform(s.viewSize)
					s.pan = s.pan.Add(c.Sub(s.localPoint(t.pinchAnchor)))
					s.transform(s.viewSize)
					return
				}
				if s.zoom > 1 || s.viewMode != displayFit {
					s.pan = s.pan.Add(d)
					s.transform(s.viewSize)
					return
				}
			}
			x, y := ptOf(t.cursor)
			// Fingers up scroll the content up, as on a Mac's trackpad.
			s.wheel(gtx, d.Mul(-1), imagePt(x, y))
		}
	case pointer.Release, pointer.Cancel:
		if ev.Kind == pointer.Cancel {
			s.cancelTouch()
			return
		}
		if _, ok := t.fingers[ev.PointerID]; !ok {
			return
		}
		delete(t.fingers, ev.PointerID)
		if len(t.fingers) > 0 {
			if len(t.fingers) == 1 { // back to one finger: keep moving from it
				for id, f := range t.fingers {
					f.start = f.last
					t.fingers[id] = f
				}
			}
			return
		}
		held := at.Sub(t.startAt)
		x, y := ptOf(t.cursor)
		switch {
		case t.dragging:
			s.input.Pointer(0, imagePt(x, y), false)
		case t.moved:
		case t.most == 2 && held < tapTime:
			s.click(rfb.ButtonRight, t.cursor)
		case t.most == 1 && s.mode == modeTrackpad && held < tapTime:
			s.click(rfb.ButtonLeft, t.cursor)
			t.lastTapAt = at
		case t.most == 1 && s.mode == modeTouch:
			p := s.clampRemote(s.remoteF(ev.Position))
			t.cursor = p
			if held >= longPress {
				s.click(rfb.ButtonRight, p)
			} else {
				s.click(rfb.ButtonLeft, p)
			}
		}
		t.dragging = false
	}
}

func (s *screen) click(b uint8, p f32.Point) {
	x, y := ptOf(p)
	s.input.Pointer(0, imagePt(x, y), true)
	s.input.Pointer(b, imagePt(x, y), false)
	s.input.Pointer(0, imagePt(x, y), false)
	s.showCursor()
}

// showCursor draws the remote cursor at the trackpad pointer.
func (s *screen) showCursor() {
	if s.mode == modeTrackpad {
		s.revealKeyboardPoint(s.touch.cursor)
		s.pointerIn, s.pointerAt = true, s.localPoint(s.touch.cursor)
	}
}

func (s *screen) centroid() f32.Point {
	var c f32.Point
	for _, f := range s.touch.fingers {
		c = c.Add(f.last)
	}
	return c.Mul(1 / float32(max(1, len(s.touch.fingers))))
}

func (s *screen) fingerDistance() float32 {
	if len(s.touch.fingers) != 2 {
		return 0
	}
	var first f32.Point
	seen := false
	for _, finger := range s.touch.fingers {
		if seen {
			delta := first.Sub(finger.last)
			return float32(math.Hypot(float64(delta.X), float64(delta.Y)))
		}
		first, seen = finger.last, true
	}
	return 0
}
