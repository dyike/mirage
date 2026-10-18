package ui

import (
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
)

type toolbarBox struct {
	at, size f32.Point
}

type toolbarDrag struct {
	active, moved bool
	grab          f32.Point
}

// The conditional drag path handles broadcast Cancel events even when their
// zero pointer ID differs from the captured finger's ID.
func acceptToolbarDrag(_, _ float32) bool { return true }

func (s *sessionView) toolbarGeometry(cx *el.Context) toolbarBox {
	width, _ := cx.ViewportSize()
	// Five actions, a drag grip and the existing hide button: seven 44dp
	// targets, six 2dp gaps and 6dp padding on either side.
	size := f32.Pt(332, 56)
	if s.hideBar {
		size = f32.Pt(48, 48)
	}
	size.X = min(size.X, max(48, width-24))
	anchor := s.barPosition
	if !s.barPlaced {
		anchor = f32.Pt(width/2, 12)
		if width < 522 {
			anchor.Y = 76 // leave the information button accessible
		}
	}
	return s.clampToolbar(cx, toolbarBox{at: f32.Pt(anchor.X-size.X/2, anchor.Y), size: size})
}

// When collapsed, the key bar leaves just its keyboard launcher at the
// bottom-right. The expanded key bar owns the single collapse control.
func (s *sessionView) keyboardButton(cx *el.Context) el.Element {
	button := control().ID("session-keyboard").Name("Keyboard").Size(el.Dp(48)).Rounded(14).
		Center().Bg(colChrome).Border(1, theme.RGB(0x2E3034)).Shadow(theme.ElevationLg).
		CursorPointer().OnClick(func() {
		s.panel = ""
		s.showNumbers, s.showSymbols, s.showFn = false, false, false
		s.screen.setKeyboard(true)
	}).Child(icon(cx, "keyboard", 24, colOnChrome))
	return el.Div().Absolute().Right(12).Bottom(12).Child(button)
}

func (s *sessionView) clampToolbar(cx *el.Context, box toolbarBox) toolbarBox {
	width, height := cx.ViewportSize()
	if s.screen.keyboard {
		height -= s.keyBarHeight()
	} else {
		height -= 60 // leave the collapsed keyboard launcher unobstructed
	}
	box.at.X = max(12, min(max(12, width-box.size.X-12), box.at.X))
	box.at.Y = max(12, min(max(12, height-box.size.Y-12), box.at.Y))
	return box
}

func (s *sessionView) floatingToolbar(cx *el.Context, box toolbarBox) el.Element {
	var content el.Element
	if s.hideBar {
		content = control().ID("show-bar").Size(el.Dp(48)).Rounded(24).Center().Cursor(pointer.CursorGrab).
			Name("Show toolbar").Bg(colChrome).Border(1, colChromeHi).Shadow(theme.ElevationLg).
			DragAccept(acceptToolbarDrag).OnDrag(s.dragToolbar(cx, box)).OnClick(func() {
			if !s.barDrag.active || !s.barDrag.moved {
				s.setToolbarHidden(false)
			}
		}).Child(el.Div().Disabled(true).Child(icon(cx, "toolbar", 24, colOnChrome)))
	} else {
		content = s.toolbar(cx, box)
	}
	return el.Div().Absolute().Left(box.at.X).Top(box.at.Y).Child(content)
}

func (s *sessionView) setToolbarHidden(hidden bool) {
	s.hideBar, s.panel = hidden, ""
	s.barDrag.active = false
	if s.screen.keyboard {
		s.screen.focusKeyboard()
	}
}

func (s *sessionView) dragToolbar(cx *el.Context, box toolbarBox) func(el.DragEvent) {
	return func(ev el.DragEvent) {
		at := f32.Pt(ev.X, ev.Y)
		switch ev.Kind {
		case el.DragStart:
			s.barDrag = toolbarDrag{active: true, grab: at}
			s.panel = ""
			s.screen.cancelTouch()
			if s.screen.keyboard {
				s.screen.focusKeyboard()
			}
		case el.DragMove, el.DragEnd:
			if !s.barDrag.active {
				return
			}
			delta := at.Sub(s.barDrag.grab)
			if !ev.Canceled && (s.barDrag.moved || delta.X*delta.X+delta.Y*delta.Y > 36) {
				s.barDrag.moved = true
				// Coordinates are relative to the last painted handle. Use
				// that frame's origin, not an accumulated total; this avoids
				// feedback/jumps when the dragged element itself moves.
				moved := s.clampToolbar(cx, toolbarBox{at: box.at.Add(delta), size: box.size})
				s.barPosition = f32.Pt(moved.at.X+box.size.X/2, moved.at.Y)
				s.barPlaced = true
			}
			if ev.Kind == el.DragEnd {
				s.barDrag.active = false
			}
		}
	}
}
