package ui

import (
	"image"
	"math"
	"time"
	"unicode"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/ui/core"

	"github.com/dyike/mirage/internal/inputtrace"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// Touch input on iPad, and the keyboard pieces the session view drives.
//
// Trackpad mode moves a pointer of our own, like a laptop's trackpad: one
// finger moves it, a tap clicks, two fingers scroll and a two-finger tap is
// a right click. Direct mode acts where the finger is:
// tap clicks, a drag presses and drags, two fingers scroll and a two-finger
// tap is a right click. In direct mode, touching and holding still presses
// the left button to select text (selection.go). In trackpad mode only
// three fingers drag, as on a Mac: the button goes down at the pointer, the
// pointer follows the fingers, and lifting one ends the selection. One
// finger there never holds the button, so a resting or returning finger
// cannot drag by accident. Repeated taps in direct
// mode click where the first one did, so the remote sees a double or triple
// click. A mouse or trackpad connected to the iPad keeps the pointer path in
// screen.go.

type pointerMode int

const (
	modeTrackpad pointerMode = iota
	modeTouch
)

const (
	twoFingerTapTime = 500 * time.Millisecond
	doubleTap        = 300 * time.Millisecond
	multiTap         = 400 * time.Millisecond // between taps of a direct-mode double or triple click
	selectHold       = 400 * time.Millisecond // still finger before a direct-mode selection starts
	trackpadTapTime  = 500 * time.Millisecond
	trackpadGain     = 1.6 // remote pixels per local pixel, before scaling
	trackpadTapSlop  = 10  // dp; tolerates tap drift without delaying movement
	doubleTapSlop    = 40  // dp; a new touch elsewhere must not arm a drag
)

type finger struct {
	start, last f32.Point
	travelFrom  f32.Point
	travel      float32
}

type touchState struct {
	fingers       map[pointer.ID]finger
	most          int // fingers in this gesture
	moved         bool
	startAt       time.Time
	lastTapAt     time.Time
	lastTapFinger f32.Point
	tapCursor     f32.Point // click at touch-down, not at the end of finger drift
	secondTap     bool      // a tap soon after a tap, near it: a double click
	dragging      bool      // left button held by the gesture
	cursor        f32.Point // trackpad pointer, remote pixels
	cursorSet     bool
	scrollFrom    f32.Point // two-finger centroid
	pinchFrom     f32.Point // initial two-finger centroid for scroll-vs-pinch lock
	pinchDistance float32
	pinchZoom     float32
	pinchAnchor   f32.Point
	pinching      bool
	// Two-finger remote scrolling, for momentum after the lift.
	scrollVel     f32.Point
	scrollPending f32.Point // movement not yet in scrollVel
	scrollAt      time.Time // start of the pending interval
	scrollLast    time.Time // latest scroll sample
	scrollPos     image.Point
	remoteScroll  bool

	pressedAt  time.Time // wall clock of the first finger, for the hold timer
	selecting  bool      // a hold or a handle started this drag: magnifier on, actions on lift
	selectFrom f32.Point // remote point where the selection's button went down
	handle     int       // nonzero while a finger drags a selection handle
	threeEdit  threeFingerGesture
	threeDrag  bool      // a trackpad three-finger drag holds the button
	grab       f32.Point // from the finger to the grabbed handle's end, widget pixels

	// The last direct-mode tap, so the next one clicks the same pixel.
	tapAt     time.Time
	tapFinger f32.Point
	tapRemote f32.Point
	taps      int // taps in the current series
}

func (s *screen) setMode(m pointerMode) {
	s.cancelTouch()
	s.dismissSelection()
	s.mode = m
	s.touchPointer = m == modeTrackpad
	if m == modeTrackpad && s.touch.cursorSet && !s.touchCursorVisible() {
		s.touch.cursorSet = false // do not resurrect a pointer outside the viewport
	}
	s.pointerIn = m == modeTrackpad && s.touch.cursorSet
	s.showCursor()
}

func (s *screen) cancelTouch() {
	s.keyboardScroll.active = false
	if s.touch.dragging {
		s.input.Pointer(0, imagePt(ptOf(s.touch.cursor)), false)
	}
	s.touch.dragging = false
	s.touch.secondTap = false
	s.touch.selecting = false
	s.touch.pressedAt = time.Time{}
	s.touch.handle, s.touch.grab = 0, f32.Point{}
	s.touch.threeDrag, s.touch.threeEdit = false, threeIdle
	s.touch.lastTapAt = time.Time{}
	s.touch.tapAt = time.Time{}
	clear(s.touch.fingers)
	s.stopGlide()
}

// setKeyboard shows or hides the on-screen keyboard at the next layout.
func (s *screen) setKeyboard(on bool) {
	inputtrace.Keyboard("UI request show=%v previous=%v pending=%v textEvents=%v", on, s.keyboard, s.kbdPending, s.textEvents)
	if window := core.CurrentWindow(); window != nil {
		inputtrace.Keyboard("UI request windowFocused=%v", window.Focused())
	}
	if on != s.keyboard {
		s.cancelTouch()
	}
	if on && !s.keyboard && s.keyboardPanning && s.unobscuredCanvas == (image.Point{}) && s.keyboardView == (image.Point{}) {
		// Without native window geometry, retain the canvas through IME dismissal.
		s.keyboardView = s.canvas
		if s.keyboardView == (image.Point{}) {
			// The screen can receive input before its first framebuffer.
			s.keyboardView = s.viewSize
			s.keyboardView.Y += s.dockReserve
		}
	}
	s.keyboard, s.kbdPending = on, true
	s.refocusing = on
	if !on {
		s.releaseLatched()
	}
}

func (s *screen) focusKeyboard() {
	if s.desktopFocusOnly {
		return
	}
	s.kbdPending, s.refocusing = true, true
}

// applyKeyboard runs in Layout, where commands can be executed.
func (s *screen) applyKeyboard(gtx core.C) {
	if s.desktopFocusOnly {
		s.kbdPending = false
		return
	}
	if !s.kbdPending || !gtx.Enabled() {
		return
	}
	// Keep the user's request pending while another app owns the window.
	// A resize or reconnect can otherwise reopen the IME in the background.
	if window := core.CurrentWindow(); window != nil && !window.Focused() {
		return
	}
	s.kbdPending = false
	inputtrace.Keyboard("UI dispatch show=%v", s.keyboard && s.textEvents)
	gtx.Execute(key.FocusCmd{Tag: s})
	gtx.Execute(key.SoftKeyboardCmd{Show: s.keyboard && s.textEvents})
}

const modifierDoubleTapWindow = 400 * time.Millisecond

func (s *screen) latched(sym uint32) bool { return s.latch[sym] }
func (s *screen) locked(sym uint32) bool  { return s.latchLocked[sym] }

// toggleLatch implements 3-state modifier ergonomics:
//   - Single tap: latch for the next key.
//   - Double tap (within 400ms): lock across multiple keys.
//   - Tap again (after window or while locked): release.
func (s *screen) toggleLatch(sym uint32) {
	if s.latch == nil {
		s.latch = map[uint32]bool{}
	}
	if s.latchLocked == nil {
		s.latchLocked = map[uint32]bool{}
	}
	if s.latchLastTap == nil {
		s.latchLastTap = map[uint32]time.Time{}
	}
	now := time.Now()
	if s.latchLocked[sym] {
		delete(s.latchLocked, sym)
		delete(s.latch, sym)
		delete(s.latchLastTap, sym)
		s.input.Key(sym, false)
		return
	}
	if s.latch[sym] {
		if prev := s.latchLastTap[sym]; !prev.IsZero() && now.Sub(prev) <= modifierDoubleTapWindow {
			s.latchLocked[sym] = true
			return
		}
		delete(s.latch, sym)
		delete(s.latchLastTap, sym)
		s.input.Key(sym, false)
		return
	}
	s.latch[sym] = true
	s.latchLastTap[sym] = now
	s.input.Key(sym, true)
}

func (s *screen) releaseLatched() {
	for sym := range s.latch {
		s.input.Key(sym, false)
	}
	clear(s.latch)
	clear(s.latchLocked)
	clear(s.latchLastTap)
}

// tap presses and releases a key, then any non-locked latched modifiers.
func (s *screen) tap(sym uint32) {
	keys := []rfb.Key{{Keysym: sym, Down: true}, {Keysym: sym}}
	s.sendTypedKeys(keys)
}

// Include non-locked latched modifier releases in the same ordered input batch.
func (s *screen) sendTypedKeys(keys []rfb.Key) {
	for sym := range s.latch {
		if s.latchLocked[sym] {
			continue
		}
		keys = append(keys, rfb.Key{Keysym: sym})
		delete(s.latch, sym)
		delete(s.latchLastTap, sym)
	}
	s.input.Keys(keys)
}

// shifted are the US-layout characters typed with Shift. Apple's key
// events carry key codes, so Shift must be held for them.
const shifted = `~!@#$%^&*()_+{}|:"<>?`

// typeText types text from the on-screen keyboard.
func (s *screen) typeText(text string) {
	s.dismissSelection() // typing replaces the selection
	keys := make([]rfb.Key, 0, 2*len(text))
	for _, r := range text {
		sym := rfb.RuneKeysym(r)
		switch r {
		case '\n', '\r':
			sym = rfb.XKReturn
		case '\t':
			sym = rfb.XKTab
		}
		shift := (unicode.IsUpper(r) || r < 0x80 && containsRune(shifted, r)) && !s.latch[rfb.XKShiftL] && !s.keys.pressed(rfb.XKShiftL)
		if shift {
			keys = append(keys, rfb.Key{Keysym: rfb.XKShiftL, Down: true})
		}
		keys = append(keys, rfb.Key{Keysym: sym, Down: true}, rfb.Key{Keysym: sym})
		if shift {
			keys = append(keys, rfb.Key{Keysym: rfb.XKShiftL})
		}
		if r == '\n' || r == '\r' || r == '\t' {
			for sym := range s.latch {
				if s.latchLocked[sym] {
					continue
				}
				keys = append(keys, rfb.Key{Keysym: sym})
				delete(s.latch, sym)
				delete(s.latchLastTap, sym)
			}
		}
	}
	s.sendTypedKeys(keys)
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
	b := s.displayBounds()
	p.X = max(float32(b.Min.X), min(float32(b.Max.X-1), p.X))
	p.Y = max(float32(b.Min.Y), min(float32(b.Max.Y-1), p.Y))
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
		s.touchPointer = true
		if s.mode == modeTouch {
			s.pointerIn = false
		}
		// el's background clears focus before our press reclaims it. The
		// transient FocusEvent must not cancel the gesture we just started.
		s.refocusing = s.keyboard
		gtx.Execute(key.FocusCmd{Tag: s})
		if len(t.fingers) == 0 {
			// Returning from another app may retain Gio's focused tag. A
			// touch still needs to offer the newly copied native content.
			if s.richClipboard() {
				s.requestClipboard(gtx)
			}
			s.stopGlide() // touching stops a glide, as in UIKit
			t.scrollVel, t.scrollPending, t.scrollAt, t.scrollLast, t.remoteScroll = f32.Point{}, f32.Point{}, time.Time{}, time.Time{}, false
			t.most, t.moved, t.startAt = 0, false, at
			t.pinching, t.selecting = false, false
			t.handle, t.grab = 0, f32.Point{}
			t.pressedAt = wallNow(gtx)
			if !t.cursorSet {
				t.cursor, t.cursorSet = s.clampRemote(s.remoteF(ev.Position)), true
			}
			t.tapCursor = t.cursor
			sinceTap := at.Sub(t.lastTapAt)
			near := ev.Position.Sub(t.lastTapFinger)
			limit := float32(gtx.Dp(doubleTapSlop))
			t.secondTap = s.mode == modeTrackpad && !t.lastTapAt.IsZero() &&
				sinceTap >= 0 && sinceTap < doubleTap && near.X*near.X+near.Y*near.Y <= limit*limit
			// A double tap is two complete clicks, never a button held from
			// the second press.
			t.lastTapAt = time.Time{}
			if !s.grabHandle(gtx, ev.Position) {
				s.dismissSelection() // any other touch leaves the selection
			}
		}
		previousMost := t.most
		t.fingers[ev.PointerID] = finger{start: ev.Position, last: ev.Position, travelFrom: ev.Position}
		t.most = max(t.most, len(t.fingers))
		if len(t.fingers) == 2 {
			t.secondTap = false
			if t.dragging {
				s.input.Pointer(0, imagePt(ptOf(t.cursor)), false)
				t.dragging = false
			}
			t.selecting, t.handle = false, 0
			t.lastTapAt = time.Time{}
			t.scrollFrom = s.centroid()
			t.pinchFrom = t.scrollFrom
			t.pinchDistance = s.fingerDistance()
			t.pinchZoom = s.zoom
			if t.pinchZoom <= 0 {
				t.pinchZoom = 1
			}
			t.pinchAnchor = s.remoteF(t.scrollFrom)
		}
		if s.onThreeFingerEdit != nil && previousMost >= 3 {
			t.threeEdit = threeIdle
			if t.threeDrag {
				s.endThreeDrag()
			}
			return
		}
		if len(t.fingers) == 3 {
			if s.onThreeFingerEdit != nil && !t.moved {
				t.threeEdit = threePending
				t.scrollFrom = s.centroid()
				for id, f := range t.fingers {
					f.start = f.last
					t.fingers[id] = f
				}
			} else if s.mode == modeTrackpad && !t.threeDrag {
				s.startThreeDrag(s.centroid())
			}
		}
	case pointer.Drag:
		f, ok := t.fingers[ev.PointerID]
		if !ok {
			return
		}
		if s.onThreeFingerEdit != nil && t.most >= 3 && !t.threeDrag {
			f.last = ev.Position
			t.fingers[ev.PointerID] = f
			if t.threeEdit == threePending {
				d := f.last.Sub(f.start)
				t.moved = t.moved || d.X*d.X+d.Y*d.Y > slop*slop
				if len(t.fingers) == 3 {
					t.threeEdit = t.classifyThreeFingers(slop)
					if t.threeEdit == threeTranslate {
						if s.mode == modeTouch {
							t.cursor = s.clampRemote(s.remoteF(t.scrollFrom))
							t.cursorSet = true
						}
						s.startThreeDrag(t.scrollFrom)
						s.moveThreeDrag()
					}
				}
			}
			return
		}
		if t.threeDrag {
			f.last = ev.Position
			t.fingers[ev.PointerID] = f
			s.moveThreeDrag()
			return
		}
		d := ev.Position.Sub(f.last)
		// Ignore sub-2dp sensor noise in gesture classification, but not in
		// pointer motion. Otherwise a stationary, jittery tap can accumulate
		// enough path length to look like a back-and-forth swipe.
		segment := ev.Position.Sub(f.travelFrom)
		if length := float32(math.Hypot(float64(segment.X), float64(segment.Y))); length >= float32(gtx.Dp(2)) {
			f.travel += length
			f.travelFrom = ev.Position
		}
		f.last = ev.Position
		t.fingers[ev.PointerID] = f
		tapSlop := slop
		if s.mode == modeTrackpad && t.most == 1 {
			tapSlop = float32(gtx.Dp(trackpadTapSlop))
		}
		distance := ev.Position.Sub(f.start)
		if distance.X*distance.X+distance.Y*distance.Y > tapSlop*tapSlop ||
			s.mode == modeTrackpad && t.most == 1 && f.travel > tapSlop {
			t.moved = true
		}
		switch len(t.fingers) {
		case 1:
			if t.most > 1 {
				return
			}
			if t.handle != 0 { // the grabbed end follows the finger in both modes
				if d == (f32.Point{}) {
					return
				}
				t.cursor = s.clampRemote(s.remoteF(ev.Position.Add(t.grab)))
				s.input.Pointer(rfb.ButtonLeft, imagePt(ptOf(t.cursor)), true)
				s.showCursor()
				return
			}
			if s.mode == modeTrackpad {
				// A trackpad moves the pointer from the first sample. Waiting
				// for the direct-touch drag threshold caused a dead zone and
				// discarded every small displacement before that threshold.
				if d == (f32.Point{}) {
					return
				}
				if t.moved {
					t.secondTap = false // a swipe after a tap is not a double click
				}
				t.cursor = s.clampRemote(t.cursor.Add(d.Mul(trackpadGain / max(s.scale, 0.01))))
			} else {
				if !t.moved && !t.selecting {
					return
				}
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
			if s.canvas.Y > s.viewSize.Y+s.dockReserve {
				// With the keyboard covering part of the desktop, two fingers
				// always move the local viewport, in either input mode. Do not
				// interpret sequential finger events as a pinch or remote wheel.
				// The key dock alone must leave zoom and remote scrolling usable.
				// UIKit can send tiny move samples even during a tap. Wait
				// for scroll intent before consuming the right-click gesture.
				if !t.moved {
					return
				}
				t.scrollFrom = c
				s.pan.X += d.X
				s.keyboardOffset += d.Y
				s.transform(s.viewSize)
				return
			}
			if s.mode == modeTouch && !t.pinching && !t.remoteScroll {
				distance := s.fingerDistance()
				deltaDist := float32(math.Abs(float64(distance - t.pinchDistance)))
				centroidMove := float32(math.Hypot(float64(c.X-t.pinchFrom.X), float64(c.Y-t.pinchFrom.Y)))
				pinchSlop := max(slop*2, 16)
				if t.pinchDistance > 0 && deltaDist > pinchSlop && deltaDist > centroidMove*1.1 {
					t.pinching = true
					t.moved = true
				}
			}
			// Until movement wins, this can still be a two-finger tap.
			// Never send a wheel/pan first and a right click on release.
			if !t.moved {
				return
			}
			t.scrollFrom = c
			if s.mode == modeTouch {
				distance := s.fingerDistance()
				if t.pinching {
					s.zoom = max(0.5, min(4, t.pinchZoom*distance/t.pinchDistance))
					s.transform(s.viewSize)
					s.pan = s.pan.Add(c.Sub(s.localPoint(t.pinchAnchor)))
					s.transform(s.viewSize)
					return
				}
				t.remoteScroll = true
				if s.zoom > 1 || s.viewMode != displayFit {
					s.pan = s.pan.Add(d)
					s.transform(s.viewSize)
					return
				}
				// In touch mode, scroll at the current two-finger location rather
				// than a stale cursor from an earlier single-finger tap.
				t.cursor = s.clampRemote(s.remoteF(c))
				t.cursorSet = true
			}
			x, y := ptOf(t.cursor)
			// Fingers up scroll the content up, as on a Mac's trackpad.
			s.wheel(gtx, d.Mul(-1), imagePt(x, y))
			s.trackScroll(d.Mul(-1), imagePt(x, y), at)
		}
	case pointer.Release, pointer.Cancel:
		if ev.Kind == pointer.Cancel {
			s.cancelTouch()
			return
		}
		f, ok := t.fingers[ev.PointerID]
		if !ok {
			return
		}
		if ev.Position != f.last {
			// UIKit's final sample can arrive only with the lift. Apply it
			// before classifying the gesture or releasing a dragged button.
			move := ev
			move.Kind = pointer.Drag
			// A drag receives its final sample before the button goes up.
			s.touchEvent(gtx, move)
		}
		delete(t.fingers, ev.PointerID)
		if t.threeDrag {
			s.endThreeDrag() // lifting any finger ends it, as on a Mac
		}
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
		case t.threeEdit == threeCopy || t.threeEdit == threePaste:
			letter := 'c'
			if t.threeEdit == threePaste {
				letter = 'v'
			}
			s.onThreeFingerEdit(rfb.RuneKeysym(letter))
			if s.haptic != nil {
				s.haptic()
			}
		case t.threeEdit == threePending:
			if !t.moved && held < trackpadTapTime {
				anchor := t.cursor
				if s.mode == modeTouch {
					anchor = s.clampRemote(s.remoteF(t.scrollFrom))
				}
				s.offerSelection(anchor, anchor)
				gtx.Execute(op.InvalidateCmd{})
			}
		case t.dragging:
			s.input.Pointer(0, imagePt(x, y), false)
			if t.selecting {
				s.offerSelection(t.selectFrom, t.cursor)
			}
		case t.moved:
			s.flick(gtx, at)
		case t.most == 2 && held < twoFingerTapTime:
			if s.mode == modeTrackpad {
				t.cursor = t.tapCursor
			}
			s.click(rfb.ButtonRight, t.cursor)
		case t.most == 1 && s.mode == modeTrackpad && held < trackpadTapTime:
			t.cursor = t.tapCursor
			s.click(rfb.ButtonLeft, t.cursor)
			t.lastTapAt = at
			t.lastTapFinger = f.start
		case t.most == 1 && s.mode == modeTouch:
			p := s.clampRemote(s.remoteF(f.start))
			// A quick tap near the last one clicks the same remote pixel, so
			// finger drift cannot break the remote's double click.
			near := f.start.Sub(t.tapFinger)
			limit := float32(gtx.Dp(doubleTapSlop))
			now := wallNow(gtx)
			if !t.tapAt.IsZero() && t.pressedAt.Sub(t.tapAt) < multiTap && near.X*near.X+near.Y*near.Y <= limit*limit {
				p = t.tapRemote
				t.taps++
			} else {
				t.taps = 1
				t.tapFinger, t.tapRemote = f.start, p
			}
			t.tapAt = now
			t.cursor = p
			s.click(rfb.ButtonLeft, p)
		}
		t.threeEdit = threeIdle
		t.dragging = false
		t.secondTap = false
		t.selecting, t.handle, t.grab = false, 0, f32.Point{}
	}
}

func (s *screen) click(b uint8, p f32.Point) {
	if b == rfb.ButtonLeft {
		s.keyboardAnchor, s.keyboardAnchorSet = p, true
	}
	s.resetTextInput()
	x, y := ptOf(p)
	s.input.Pointer(0, imagePt(x, y), true)
	s.input.Pointer(b, imagePt(x, y), false)
	s.input.Pointer(0, imagePt(x, y), false)
	s.showCursor()
}

// showCursor draws the remote cursor at the trackpad pointer.
func (s *screen) showCursor() {
	if s.mode == modeTrackpad {
		s.touchPointer = true
		s.ensureTouchCursor()
		if !s.touch.cursorSet {
			return
		}
		s.revealTouchPointer(s.touch.cursor)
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
