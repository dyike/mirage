package ui

import (
	"image"
	"math"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/ui/core"
)

// Momentum scrolling after a two-finger flick, as UIScrollView does: the
// remote content keeps moving at the lift velocity and decelerates at
// UIKit's normal rate. Any new touch stops it.
const (
	momentumDecay   = 0.998                 // velocity kept per millisecond (UIScrollView normal)
	momentumStart   = 300                   // dp/s: slower lifts just stop
	momentumStop    = 15                    // dp/s: below this the glide ends
	momentumStale   = 80 * time.Millisecond // a pause before lifting cancels the flick
	momentumSmooth  = 0.4                   // weight of the newest velocity sample
	momentumSample  = 4 * time.Millisecond  // shortest interval for a velocity sample
	momentumMaxStep = 50 * time.Millisecond // a late frame does not jump
)

type momentum struct {
	v      f32.Point // local pixels per second, in wheel direction
	pos    image.Point
	last   time.Time
	active bool
}

// trackScroll records a two-finger wheel movement d (wheel direction) at.
// Both fingers' samples often share a timestamp, so movement accumulates
// until at least momentumSample has passed before it becomes a velocity.
func (s *screen) trackScroll(d f32.Point, pos image.Point, at time.Time) {
	t := &s.touch
	if t.scrollAt.IsZero() || at.Sub(t.scrollLast) > momentumStale {
		t.scrollVel, t.scrollPending, t.scrollAt = f32.Point{}, f32.Point{}, at
	}
	t.scrollPending = t.scrollPending.Add(d)
	if dt := at.Sub(t.scrollAt); dt >= momentumSample {
		inst := t.scrollPending.Mul(float32(1 / dt.Seconds()))
		if t.scrollVel == (f32.Point{}) {
			t.scrollVel = inst
		} else {
			t.scrollVel = t.scrollVel.Mul(1 - momentumSmooth).Add(inst.Mul(momentumSmooth))
		}
		t.scrollPending, t.scrollAt = f32.Point{}, at
	}
	t.scrollLast, t.scrollPos, t.remoteScroll = at, pos, true
}

// flick starts momentum when the fingers lift from a fast remote scroll.
func (s *screen) flick(gtx core.C, at time.Time) {
	t := &s.touch
	v := t.scrollVel
	speed := float32(math.Hypot(float64(v.X), float64(v.Y)))
	if !s.localMomentum || !t.remoteScroll || t.pinching || at.Sub(t.scrollLast) > momentumStale || speed < float32(gtx.Dp(momentumStart)) {
		return
	}
	s.glide = momentum{v: v, pos: t.scrollPos, active: true}
	gtx.Execute(op.InvalidateCmd{})
}

func (s *screen) stopGlide() { s.glide.active = false }

// glideTick advances momentum by one frame.
func (s *screen) glideTick(gtx core.C) {
	g := &s.glide
	if !g.active { // a measuring pass sees the same time: dt is zero
		return
	}
	now := wallNow(gtx)
	if g.last.IsZero() {
		g.last = now
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	dt := min(now.Sub(g.last), momentumMaxStep)
	g.last = now
	if dt <= 0 {
		gtx.Execute(op.InvalidateCmd{})
		return
	}
	s.wheel(gtx, g.v.Mul(float32(dt.Seconds())), g.pos)
	g.v = g.v.Mul(float32(math.Pow(momentumDecay, float64(dt.Milliseconds()))))
	if float32(math.Hypot(float64(g.v.X), float64(g.v.Y))) < float32(gtx.Dp(momentumStop)) {
		g.active = false
		return
	}
	gtx.Execute(op.InvalidateCmd{})
}
