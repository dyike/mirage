package ui

import (
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
)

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
