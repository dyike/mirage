package ui

import (
	"image"
	"image/color"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"

	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// Selecting text by touch: in direct mode a finger held still presses the
// left button under it; in trackpad mode three fingers press it at the
// pointer and move it. A magnifier shows the pixels under the drag, and lifting offers Cut, Copy,
// Paste and Delete, which send the remote's own editing keys. In direct mode a
// dragged selection keeps a handle at each end; dragging one selects again
// from the other end, which every text view understands, so a selection
// that missed a few characters is fixed without starting over. Trackpad
// mode has no handles: its finger moves the pointer anywhere on the screen
// and must not catch one.

const (
	magnifierRadius = 64  // dp
	magnifierGap    = 36  // dp between the magnifier and the point it shows
	magnifierZoom   = 2.5 // over the current view scale
	edgeScrollZone  = 44  // dp from the view's edge where a selection pans it
	edgeScrollSpeed = 14  // dp per frame at the very edge
	handleReach     = 30  // dp around a handle's knob or end that grabs it
	handleKnob      = 7   // dp, knob radius
	handleBar       = 11  // dp from the selection point to each end of the bar
	// bubbleLife is how long the actions and handles stay without use; a
	// touch elsewhere, a key or the mouse dismisses them sooner.
	bubbleLife = 5 * time.Second
)

// selectionBubble is the Cut, Copy, Paste and Delete bar offered after a
// selection, with the selection's ends in remote pixels. The bar points at
// to, where the selection ended.
type selectionBubble struct {
	from, to f32.Point
	handles  bool // a dragged selection: its ends can be adjusted
	until    time.Time
}

// wallNow is the frame's clock: pointer events carry device time, which
// cannot be compared with the deadline of a redraw.
func wallNow(gtx core.C) time.Time {
	if !gtx.Now.IsZero() {
		return gtx.Now
	}
	return time.Now()
}

// selectionTick runs every frame. It starts a selection once a single
// finger has been still for selectHold, pans the view while a selection
// touches its edge, and retires an old bubble.
func (s *screen) selectionTick(gtx core.C) {
	if !gtx.Enabled() {
		// Measurement cannot consume a queued release/cancel. Starting a
		// hold here can turn a completed tap into a selection on the draw pass.
		return
	}
	now := wallNow(gtx)
	t := &s.touch
	if s.holdReady() {
		if due := t.pressedAt.Add(selectHold); now.Before(due) {
			gtx.Execute(op.InvalidateCmd{At: due})
		} else {
			s.startSelection()
		}
	}
	if t.selecting && s.edgeScroll(gtx) {
		gtx.Execute(op.InvalidateCmd{})
	}
	if s.buttons&rfb.ButtonLeft != 0 && !s.touchPointer && s.panSelectionAt(gtx, s.pointerAt) {
		// Physical mouse selections need the same viewport panning as touch.
		// Otherwise a selection stops at the visible part of a zoomed desktop.
		s.lastSent = s.remotePoint(s.pointerAt)
		s.input.Pointer(s.buttons, s.lastSent, true)
		gtx.Execute(op.InvalidateCmd{})
	}
	if b := s.bubble; b != nil {
		if now.After(b.until) {
			s.bubble = nil
		} else {
			gtx.Execute(op.InvalidateCmd{At: b.until})
		}
	}
}

// holdReady reports whether one still finger may still become a selection.
func (s *screen) holdReady() bool {
	t := &s.touch
	return s.mode == modeTouch && len(t.fingers) == 1 && t.most == 1 && !t.moved && !t.dragging && !t.selecting &&
		!t.secondTap && !t.pressedAt.IsZero() && !s.keyboardScroll.active
}

// Start the drag at the remote pointer, measuring motion from the point
// where all three fingers first touched.
func (s *screen) startThreeDrag(origin f32.Point) {
	t := &s.touch
	t.threeDrag, t.dragging, t.selecting, t.moved = true, true, true, true
	t.secondTap, t.pinching = false, false
	t.selectFrom, t.scrollFrom = t.cursor, origin
	p := imagePt(ptOf(t.cursor))
	s.input.Pointer(0, p, true)
	s.input.Pointer(rfb.ButtonLeft, p, false)
	s.showCursor()
	if s.haptic != nil {
		s.haptic()
	}
}

// moveThreeDrag moves the pointer, button held, by the fingers' movement.
func (s *screen) moveThreeDrag() {
	t := &s.touch
	c := s.centroid()
	d := c.Sub(t.scrollFrom)
	t.scrollFrom = c
	if d == (f32.Point{}) {
		return
	}
	if s.mode == modeTouch {
		t.cursor = s.clampRemote(s.remoteF(c))
	} else {
		t.cursor = s.clampRemote(t.cursor.Add(d.Mul(trackpadGain / max(s.scale, 0.01))))
	}
	s.input.Pointer(rfb.ButtonLeft, imagePt(ptOf(t.cursor)), true)
	s.showCursor()
}

// endThreeDrag releases the button and offers the selection actions if the
// drag actually covered a selection distance. The fingers still down do
// nothing until all have lifted.
func (s *screen) endThreeDrag() {
	t := &s.touch
	s.input.Pointer(0, imagePt(ptOf(t.cursor)), false)
	d := t.cursor.Sub(t.selectFrom)
	if d.X*d.X+d.Y*d.Y >= 36 {
		s.offerSelection(t.selectFrom, t.cursor)
	}
	t.threeDrag, t.dragging, t.selecting = false, false, false
	t.moved = true
}

// startSelection presses the left button under the held finger.
func (s *screen) startSelection() {
	t := &s.touch
	for _, f := range t.fingers {
		t.cursor = s.clampRemote(s.remoteF(f.start))
	}
	t.dragging, t.selecting = true, true
	t.selectFrom = t.cursor
	t.lastTapAt, t.tapAt = time.Time{}, time.Time{}
	p := imagePt(ptOf(t.cursor))
	s.input.Pointer(0, p, true)
	s.input.Pointer(rfb.ButtonLeft, p, false)
	s.showCursor()
	if s.haptic != nil {
		s.haptic()
	}
}

// edgeScroll pans a zoomed or panned view while a direct-mode selection
// holds its finger near an edge, and drags the selection with it. It
// reports whether the view moved.
func (s *screen) edgeScroll(gtx core.C) bool {
	if s.mode != modeTouch || len(s.touch.fingers) != 1 || s.scale == 0 {
		return false
	}
	var at f32.Point
	for _, f := range s.touch.fingers {
		at = f.last
	}
	if !s.panSelectionAt(gtx, at) {
		return false
	}
	s.touch.cursor = s.clampRemote(s.remoteF(at.Add(s.touch.grab)))
	s.input.Pointer(rfb.ButtonLeft, imagePt(ptOf(s.touch.cursor)), true)
	return true
}

func (s *screen) panSelectionAt(gtx core.C, at f32.Point) bool {
	if s.scale == 0 {
		return false
	}
	zone, speed := float32(gtx.Dp(edgeScrollZone)), float32(gtx.Dp(edgeScrollSpeed))
	push := func(pos, size float32) float32 {
		switch {
		case pos < zone:
			return speed * min(1, (zone-pos)/zone)
		case pos > size-zone:
			return -speed * min(1, (pos-(size-zone))/zone)
		}
		return 0
	}
	d := f32.Pt(push(at.X, float32(s.viewSize.X)), push(at.Y, float32(s.viewSize.Y)))
	if d == (f32.Point{}) {
		return false
	}
	before := s.origin
	s.pan = s.pan.Add(d)
	s.transform(s.viewSize)
	return s.origin != before
}

// offerSelection shows the selection actions for a selection from one
// remote point to another; a click selection has the same point twice.
// Handles appear only in direct mode, where a finger points at text.
func (s *screen) offerSelection(from, to f32.Point) {
	s.bubble = &selectionBubble{from: from, to: to, handles: from != to && s.mode == modeTouch, until: time.Now().Add(bubbleLife)}
}

// dismissSelection hides the actions and handles.
func (s *screen) dismissSelection() { s.bubble = nil }

// handleKnobs returns the knob centres of a selection's start and end, in
// widget pixels: above the start and below the end, as in iOS.
func (s *screen) handleKnobs(gtx core.C) (start, end f32.Point) {
	b := s.bubble
	off := float32(gtx.Dp(handleBar + handleKnob))
	start = s.localPoint(b.from).Add(f32.Pt(0, -off))
	end = s.localPoint(b.to).Add(f32.Pt(0, off))
	return start, end
}

// grabHandle starts adjusting the selection when a first finger lands on
// one of its handles: the button goes down at the other end and the
// selection follows the finger from the grabbed end.
func (s *screen) grabHandle(gtx core.C, at f32.Point) bool {
	b := s.bubble
	if b == nil || !b.handles || s.mode != modeTouch || s.scale == 0 {
		return false
	}
	reach := float32(gtx.Dp(handleReach))
	near := func(p f32.Point) bool {
		d := at.Sub(p)
		return d.X*d.X+d.Y*d.Y <= reach*reach
	}
	startKnob, endKnob := s.handleKnobs(gtx)
	var grabbed, anchor f32.Point
	switch {
	case near(endKnob) || near(s.localPoint(b.to)):
		grabbed, anchor = b.to, b.from
	case near(startKnob) || near(s.localPoint(b.from)):
		grabbed, anchor = b.from, b.to
	default:
		return false
	}
	t := &s.touch
	t.handle, t.grab = 1, s.localPoint(grabbed).Sub(at)
	t.dragging, t.selecting, t.secondTap = true, true, false
	t.selectFrom, t.cursor = anchor, grabbed
	s.input.Pointer(0, imagePt(ptOf(anchor)), true)
	s.input.Pointer(rfb.ButtonLeft, imagePt(ptOf(anchor)), false)
	s.input.Pointer(rfb.ButtonLeft, imagePt(ptOf(grabbed)), true)
	s.showCursor()
	return true
}

// drawHandles marks both ends of an adjustable selection.
func (s *screen) drawHandles(gtx core.C) {
	b := s.bubble
	if b == nil || !b.handles || s.touch.selecting || s.scale == 0 {
		return
	}
	blue := color.NRGBA{R: 10, G: 132, B: 255, A: 255}
	w, h := gtx.Dp(2), gtx.Dp(handleBar)
	startKnob, endKnob := s.handleKnobs(gtx)
	for _, end := range []struct{ point, knob f32.Point }{{s.localPoint(b.from), startKnob}, {s.localPoint(b.to), endKnob}} {
		x, y := int(end.point.X), int(end.point.Y)
		paint.FillShape(gtx.Ops, blue, clip.Rect(image.Rect(x-w/2, y-h, x+w-w/2, y+h)).Op())
		r := gtx.Dp(handleKnob)
		kx, ky := int(end.knob.X), int(end.knob.Y)
		paint.FillShape(gtx.Ops, blue, clip.Ellipse(image.Rect(kx-r, ky-r, kx+r, ky+r)).Op(gtx.Ops))
	}
}

// bubbleAnchor returns the centered top and bottom anchor points of the
// selection in widget pixels; ok is false when there is no bubble or the
// entire selection scrolled out of view.
func (s *screen) bubbleAnchor() (topMid, botMid f32.Point, ok bool) {
	if s.bubble == nil || s.scale == 0 {
		return f32.Point{}, f32.Point{}, false
	}
	a := s.localPoint(s.bubble.from)
	b := s.localPoint(s.bubble.to)
	minX, maxX := min(a.X, b.X), max(a.X, b.X)
	minY, maxY := min(a.Y, b.Y), max(a.Y, b.Y)
	vw, vh := float32(s.viewSize.X), float32(s.viewSize.Y)
	if maxX < 0 || maxY < 0 || minX > vw || minY > vh {
		return f32.Point{}, f32.Point{}, false
	}
	cx := max(0, min(vw, (a.X+b.X)/2))
	topY := max(0, min(vh, minY))
	botY := max(0, min(vh, maxY))
	return f32.Pt(cx, topY), f32.Pt(cx, botY), true
}

// bubblePoint is where the bubble points, in widget pixels; ok is false
// when there is no bubble or its point scrolled out of view.
func (s *screen) bubblePoint() (f32.Point, bool) {
	topMid, _, ok := s.bubbleAnchor()
	return topMid, ok
}

// shortcut presses modifier+letter on the remote, then hides the bubble.
func (s *screen) shortcut(modifier, letter uint32) {
	s.dismissSelection()
	s.chord(modifier, letter)
}

// chord uses the dock modifiers already held and releases its own keys in
// reverse order. sendTypedKeys also releases any one-shot latches.
func (s *screen) chord(keys ...uint32) {
	if s.input == nil {
		return
	}
	events := make([]rfb.Key, 0, 2*len(keys))
	for _, sym := range keys {
		if !s.latched(sym) {
			events = append(events, rfb.Key{Keysym: sym, Down: true})
		}
	}
	for i := len(events) - 1; i >= 0; i-- {
		events = append(events, rfb.Key{Keysym: events[i].Keysym})
	}
	s.sendTypedKeys(events)
}

// drawMagnifier shows the pixels around the selection point, enlarged,
// in a circle above it (below it at the top of the view).
func (s *screen) drawMagnifier(gtx core.C) {
	t := &s.touch
	if !t.selecting || s.scale == 0 {
		return
	}
	r := float32(gtx.Dp(magnifierRadius))
	gap := float32(gtx.Dp(magnifierGap))
	target := s.localPoint(t.cursor)
	center := f32.Pt(target.X, target.Y-gap-r)
	if center.Y-r < 0 {
		center.Y = target.Y + gap + r
	}
	center.X = max(r, min(float32(s.viewSize.X)-r, center.X))
	zoom := s.scale * magnifierZoom
	bounds := image.Rect(int(center.X-r), int(center.Y-r), int(center.X+r), int(center.Y+r))

	// A soft ring outside the lens separates it from the desktop.
	ring := float32(gtx.Dp(2))
	outer := image.Rect(bounds.Min.X-int(ring), bounds.Min.Y-int(ring), bounds.Max.X+int(ring), bounds.Max.Y+int(ring))
	paint.FillShape(gtx.Ops, color.NRGBA{R: 230, G: 230, B: 235, A: 255}, clip.Ellipse(outer).Op(gtx.Ops))

	lens := clip.Ellipse(bounds).Push(gtx.Ops)
	paint.Fill(gtx.Ops, black)
	// Remote pixel t.cursor lands on the lens centre.
	origin := center.Sub(t.cursor.Mul(zoom))
	filter := paint.FilterLinearNoMipmap
	if zoom >= 1 {
		filter = paint.FilterNearest
	}
	if s.video {
		s.paintImageScale(gtx, s.surfOp, origin, zoom, filter)
	} else {
		view := image.Rect(int(t.cursor.X-r/zoom)-1, int(t.cursor.Y-r/zoom)-1, int(t.cursor.X+r/zoom)+2, int(t.cursor.Y+r/zoom)+2)
		for _, tile := range s.tiles {
			if !view.Overlaps(image.Rectangle{Min: tile.at, Max: tile.at.Add(tile.img.Rect.Size())}) {
				continue
			}
			pos := origin.Add(f32.Pt(float32(tile.at.X), float32(tile.at.Y)).Mul(zoom))
			s.paintImageScale(gtx, tile.op, pos, zoom, filter)
		}
	}
	// The insertion point: a thin bar at the centre.
	w, h := gtx.Dp(2), gtx.Dp(22)
	bar := image.Rect(int(center.X)-w/2, int(center.Y)-h/2, int(center.X)+w-w/2, int(center.Y)+h-h/2)
	paint.FillShape(gtx.Ops, color.NRGBA{R: 10, G: 132, B: 255, A: 255}, clip.Rect(bar).Op())
	lens.Pop()
}
