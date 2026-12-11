package ui

import (
	"image"
	"image/color"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
)

type keyboardScrollDrag struct {
	active bool
	id     pointer.ID
	lastY  float32
}

// A centered actual-size desktop can start above the visible viewport.
func (s *screen) keyboardScrollTop(baseY float32) float32 {
	if s.viewMode == displayPixels {
		return max(0, -(baseY + float32(s.displayBounds().Min.Y)*s.scale))
	}
	return 0
}

// The scrollbar is local UI, not part of the remote desktop. Its 44 dp hit
// area offers one-finger panning without changing trackpad/click semantics.
func (s *screen) keyboardScrollGeometry(gtx core.C) (track, thumb image.Rectangle, minimum float32) {
	// With only the accessory visible, direct touch keeps its normal remote
	// gestures. The local scrollbar can reach the rows clipped by the dock.
	dockOnly := s.dockReserve > 0 && s.canvas.Y <= s.viewSize.Y+s.dockReserve
	if (s.viewMode == displayFit && !(dockOnly && s.mode == modeTouch)) || !s.keyboardViewportActive() || s.scale <= 0 {
		return
	}
	bottom := s.viewSize.Y
	baseY := s.origin.Y - s.keyboardOffset
	minimum = min(0, float32(bottom)-(baseY+float32(s.displayBounds().Max.Y)*s.scale))
	top := s.keyboardScrollTop(baseY)
	minimum -= top // signed travel from the top to the bottom
	if minimum >= 0 {
		return
	}
	track = image.Rect(max(0, s.viewSize.X-gtx.Dp(44)), gtx.Dp(80), s.viewSize.X, bottom-gtx.Dp(8))
	if track.Dy() < gtx.Dp(48) {
		track = image.Rectangle{}
		return
	}
	height := min(track.Dy()-gtx.Dp(16), max(gtx.Dp(32), int(float32(track.Dy())*float32(bottom)/(float32(bottom)-minimum))))
	y := track.Min.Y + int((s.keyboardOffset-top)/minimum*float32(track.Dy()-height))
	x := track.Min.X + track.Dx()/2
	thumb = image.Rect(x-gtx.Dp(3), y, x+gtx.Dp(3), y+height)
	return
}

func (s *screen) drawKeyboardScroll(gtx core.C) {
	track, thumb, _ := s.keyboardScrollGeometry(gtx)
	if track.Empty() {
		return
	}
	x := track.Min.X + track.Dx()/2
	rail := image.Rect(x-gtx.Dp(11), track.Min.Y, x+gtx.Dp(11), track.Max.Y)
	paint.FillShape(gtx.Ops, color.NRGBA{A: 150}, clip.UniformRRect(rail, gtx.Dp(11)).Op(gtx.Ops))
	paint.FillShape(gtx.Ops, color.NRGBA{R: 230, G: 230, B: 235, A: 240}, clip.UniformRRect(thumb, gtx.Dp(3)).Op(gtx.Ops))
}

func (s *screen) handleKeyboardScroll(gtx core.C, ev pointer.Event) bool {
	track, thumb, minimum := s.keyboardScrollGeometry(gtx)
	drag := &s.keyboardScroll
	if drag.active {
		// Gio broadcasts Cancel with a zero ID, even for a different finger.
		if ev.Kind == pointer.Cancel {
			drag.active = false
			return true
		}
		if ev.PointerID != drag.id {
			return true
		}
		switch ev.Kind {
		case pointer.Drag:
			if !track.Empty() {
				travel := float32(track.Dy() - thumb.Dy())
				s.keyboardOffset += (ev.Position.Y - drag.lastY) * minimum / travel
				s.transform(s.viewSize)
			}
			drag.lastY = ev.Position.Y
		case pointer.Release:
			drag.active = false
		}
		return true
	}
	if track.Empty() || !image.Pt(int(ev.Position.X), int(ev.Position.Y)).In(track) {
		return false
	}
	switch ev.Kind {
	case pointer.Press:
		s.cancelTouch()
		*drag = keyboardScrollDrag{active: true, id: ev.PointerID, lastY: ev.Position.Y}
		s.refocusing = s.keyboard
		gtx.Execute(key.FocusCmd{Tag: s})
		gtx.Execute(pointer.GrabCmd{Tag: s, ID: ev.PointerID})
		if ev.Position.Y < float32(thumb.Min.Y) || ev.Position.Y > float32(thumb.Max.Y) {
			s.keyboardOffset = s.keyboardScrollTop(s.origin.Y-s.keyboardOffset) + (ev.Position.Y-float32(track.Min.Y+thumb.Dy()/2))/float32(track.Dy()-thumb.Dy())*minimum
			s.transform(s.viewSize)
		}
	case pointer.Scroll:
		s.keyboardOffset -= ev.Scroll.Y
		s.transform(s.viewSize)
	}
	return true
}
