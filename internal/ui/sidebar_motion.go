package ui

import (
	"time"

	"github.com/dyike/mirage/internal/connection"

	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/motion"
)

const sidebarMotionDuration = 260 * time.Millisecond

func sidebarExtent(cx *el.Context, value *motion.Value, target float32, animate bool) float32 {
	if !animate {
		value.Set(target)
		return target
	}
	return value.To(cx, target, motion.Tween(sidebarMotionDuration, motion.CubicBezier(0.25, 0.1, 0.25, 1)))
}

func (l *library) homeSidebarExtent(cx *el.Context, width, height float32) float32 {
	target := float32(0)
	if l.sidebarVisible(width, height) {
		target = sidebarWidth
	}
	return sidebarExtent(cx, &l.sidebarMotion, target, l.a.desktop || (width >= 700 && !l.a.isPhoneLayout(width, height)))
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

// The first selection is already visible. Only animate a change of machine.
func (l *library) selectionProgress(cx *el.Context) float32 {
	if l.displayedID != l.selectedID {
		if l.displayedID != "" {
			l.selectionMotion.Set(0)
		}
		l.displayedID = l.selectedID
	}
	return l.selectionMotion.To(cx, 1, motion.Tween(190*time.Millisecond, motion.EaseOut))
}
