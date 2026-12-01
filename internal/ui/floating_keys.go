package ui

import (
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
)

const keyPanelMargin = 12

func floatingKeysWidth(available float32) float32 {
	return max(0, min(720, available-2*keyPanelMargin))
}

func (s *sessionView) floatingFunctionKeys(cx *el.Context) el.Element {
	viewport, _ := cx.ViewportSize()
	width := floatingKeysWidth(viewport)
	return el.Div().Name("Floating function keys").Absolute().Bottom(keyPanelMargin).Left((viewport - width) / 2).
		W(el.Dp(width)).Decorate(s.functionKeyBackground).Child(s.keyboardDock(cx))
}

// Catch input in the gaps so it does not reach the canvas behind the keys.
func (s *sessionView) functionKeyBackground(gtx core.C, draw func()) {
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, s)
	wheel := pointer.ScrollRange{Min: -1e6, Max: 1e6}
	filter := pointer.Filter{Target: s, Kinds: pointer.Press | pointer.Move | pointer.Drag | pointer.Release | pointer.Scroll, ScrollX: wheel, ScrollY: wheel}
	for {
		if _, ok := gtx.Event(filter); !ok {
			break
		}
	}
	area.Pop()
	draw()
}
