package ui

import (
	"github.com/dyike/mirage/internal/connection"
	"time"

	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/motion"
)

const sidebarMotionDuration = 200 * time.Millisecond

func sidebarExtent(cx *el.Context, value *motion.Value, target float32, desktop bool) float32 {
	if !desktop {
		value.Set(target)
		return target
	}
	return value.To(cx, target, motion.Tween(sidebarMotionDuration, motion.EaseOut))
}

func (l *library) homeSidebarExtent(cx *el.Context, width, height float32) float32 {
	target := float32(0)
	if l.sidebarVisible(width, height) {
		target = sidebarWidth
	}
	return sidebarExtent(cx, &l.sidebarMotion, target, l.a.desktop)
}

func (l *library) sessionSidebarExtent(cx *el.Context, width float32) float32 {
	if !l.a.desktop && l.a.sess.conn.Proto == connection.ProtocolSSH {
		return 0
	}
	target := float32(0)
	if !l.sidebarCollapsed() {
		target = min(sessionSidebarWidth, width)
	}
	return sidebarExtent(cx, &l.a.sess.sidebarMotion, target, l.a.desktop)
}

// Keep the sidebar's contents at their natural width while revealing them.
// The clip also excludes hidden controls from pointer hit testing.
func sidebarViewport(width float32) *el.DivEl {
	return el.Div().Name("Sidebar reveal").W(el.Dp(width)).NoShrink().Decorate(func(gtx core.C, draw func()) {
		area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
		defer area.Pop()
		draw()
	})
}
