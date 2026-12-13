package ui

import (
	"image"
	"math"
	"runtime"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
)

// A back action closes only the top local layer, using its Cancel behavior.
// Include the subpage in the identity so a gesture cannot dismiss a new page.
type backTarget struct {
	owner   any
	privacy bool
}

func (a *App) backDestination() (backTarget, func()) {
	switch {
	case a.welcome:
		return backTarget{owner: &a.welcome}, a.finishWelcome
	case a.certificate != nil:
		p := a.certificate
		return backTarget{owner: p}, func() { p.resolve(false) }
	case a.deleting != nil:
		return backTarget{owner: a.deleting}, func() { a.deleting = nil }
	case a.tunnelImport != nil:
		return backTarget{owner: a.tunnelImport}, func() { a.tunnelImport = nil }
	case a.settings != nil:
		s := a.settings
		if s.privacy {
			return backTarget{owner: s, privacy: true}, func() { s.privacy = false }
		}
		return backTarget{owner: s}, func() { a.settings = nil }
	case a.prompt != nil:
		return backTarget{owner: a.prompt}, func() { a.prompt = nil }
	case a.sess != nil && a.sess.imagePreview != nil:
		return backTarget{owner: a.sess.imagePreview}, a.sess.closeImagePreview
	case a.titleSwitcherOpen:
		return backTarget{owner: a}, a.closeTitleSwitcher
	case a.sessionPicker:
		return backTarget{owner: a}, func() { a.sessionPicker = false }
	case a.sshNewTab:
		return backTarget{owner: a}, func() {
			if a.sshNewTabHost != nil {
				a.sshNewTabHost = nil
			} else {
				a.sshNewTab = false
			}
		}
	case a.editor != nil:
		return backTarget{owner: a.editor}, a.closeEditor
	}
	return backTarget{}, nil
}

type backGesture struct {
	target   backTarget
	size     image.Point
	start    f32.Point
	id       pointer.ID
	fingers  map[pointer.ID]bool
	active   bool
	captured bool
}

func (w *appWindow) edgeBackEnabled(gtx core.C) bool {
	return runtime.GOOS == "ios" || runtime.GOOS == "android" || gtx.Metric.PxToDp(gtx.Constraints.Max.X) < 600
}

func (w *appWindow) handleBack(gtx core.C) {
	target, back := w.app.backDestination()
	g := &w.backGesture
	if target != g.target || g.size != gtx.Constraints.Max || !gtx.Enabled() {
		*g = backGesture{target: target, size: gtx.Constraints.Max}
	}
	if back == nil || !gtx.Enabled() {
		return
	}
	// Android's system back gesture and navigation button arrive as NameBack.
	// A global filter works even when a local text field has keyboard focus.
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameBack})
		if !ok {
			break
		}
		if ev, ok := ev.(key.Event); ok && ev.State == key.Press {
			*g = backGesture{}
			back()
			return
		}
	}
	if !w.edgeBackEnabled(gtx) {
		return
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: g, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		if e.Kind == pointer.Cancel {
			g.active, g.captured, g.fingers = false, false, nil
			continue
		}
		if e.Source != pointer.Touch {
			continue
		}
		scale := gtx.Metric.PxPerDp
		if scale <= 0 {
			scale = 1
		}
		delta := e.Position.Sub(g.start).Mul(1 / scale)
		dy := float32(math.Abs(float64(delta.Y)))
		switch e.Kind {
		case pointer.Press:
			if g.fingers == nil {
				g.fingers = make(map[pointer.ID]bool)
			}
			g.fingers[e.PointerID] = true
			g.active = len(g.fingers) == 1 && e.Position.X <= 24*scale
			g.captured = false
			g.start, g.id = e.Position, e.PointerID
		case pointer.Drag:
			if !g.active || e.PointerID != g.id {
				continue
			}
			if !g.captured && delta.X*delta.X+delta.Y*delta.Y >= 64 {
				// Leave vertical scrolling and leftward movement to the page.
				if delta.X <= dy*1.5 {
					g.active = false
					continue
				}
				g.captured = true
				gtx.Execute(pointer.GrabCmd{Tag: g, ID: e.PointerID})
			}
		case pointer.Release:
			delete(g.fingers, e.PointerID)
			if !g.active || e.PointerID != g.id {
				continue
			}
			complete := g.captured && delta.X >= 72 && delta.X > dy*1.5
			g.active, g.captured = false, false
			if complete {
				back()
				return
			}
		}
	}
}

func (w *appWindow) addBackGesture(gtx core.C) {
	target, back := w.app.backDestination()
	if back == nil || !gtx.Enabled() || !w.edgeBackEnabled(gtx) {
		return
	}
	g := &w.backGesture
	if target != g.target {
		*g = backGesture{target: target, size: gtx.Constraints.Max}
	}
	// Observe the page without blocking its controls. Grab only a deliberate
	// edge swipe, canceling clicks beneath it before the finger is lifted.
	// The window origin is inset on notched screens. Include the exposed
	// left safe area so a swipe can start at the physical screen edge too.
	area := clip.Rect(image.Rect(-1<<20, 0, gtx.Constraints.Max.X, gtx.Constraints.Max.Y)).Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, g)
	pass.Pop()
	area.Pop()
}
