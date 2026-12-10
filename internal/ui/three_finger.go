package ui

import (
	"math"

	"github.com/dyike/keel/gio/f32"
)

type threeFingerGesture uint8

const (
	threeIdle threeFingerGesture = iota
	threePending
	threeCopy
	threePaste
	threeTranslate
)

// Touch samples arrive one finger at a time. Wait for divergent motion
// before treating a change in spread as a pinch, and for all three fingers
// to travel together before pressing the remote mouse button.
func (t *touchState) classifyThreeFingers(slop float32) threeFingerGesture {
	var motions [3]f32.Point
	var startRadius, endRadius float32
	var displacement f32.Point
	count := 0
	length := func(v f32.Point) float32 { return float32(math.Hypot(float64(v.X), float64(v.Y))) }
	for _, f := range t.fingers {
		d := f.last.Sub(f.start)
		displacement = displacement.Add(d.Div(3))
		if length(d) > slop/2 {
			motions[count] = d
			count++
		}
	}
	if count < 2 {
		return threePending
	}
	center := length(displacement)
	end := t.scrollFrom.Add(displacement)
	for _, f := range t.fingers {
		startRadius += length(f.start.Sub(t.scrollFrom)) / 3
		endRadius += length(f.last.Sub(end)) / 3
	}
	spread := endRadius - startRadius
	for i, a := range motions[:count] {
		for _, b := range motions[:i] {
			if a.X*b.X+a.Y*b.Y < 0.5*length(a)*length(b) {
				threshold := max(slop, startRadius*0.15, center*0.75)
				switch {
				case spread > threshold:
					return threePaste
				case spread < -threshold:
					return threeCopy
				}
				return threePending
			}
		}
	}
	if count == 3 && center > slop {
		return threeTranslate
	}
	return threePending
}
