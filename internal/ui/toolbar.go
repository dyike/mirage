package ui

import (
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
)

type toolbarBox struct {
	at, size  f32.Point
	columns   int
	collapsed bool
	scroll    bool
}

type toolbarEdge uint8

const (
	toolbarTop toolbarEdge = iota
	toolbarRight
	toolbarBottom
	toolbarLeft
)

type toolbarDrag struct {
	active, moved bool
	grab          f32.Point
}

// The conditional drag path handles broadcast Cancel events even when their
// zero pointer ID differs from the captured finger's ID.
func acceptToolbarDrag(_, _ float32) bool { return true }

// Compact the chrome when rotation, window resizing or an extra keyboard row
// leaves little working space. An explicit Show toolbar lasts until the next
// viewport change; growing the viewport restores an automatically hidden bar.
func (s *sessionView) updateChromeLayout(cx *el.Context) {
	space := s.toolbarSpace(cx)
	if space != s.chromeSpace {
		s.chromeSpace = space
		s.autoHideBar = space.X < 480 || space.Y < 300
		if s.autoHideBar {
			s.panel = ""
		}
		if space.Y < 56 {
			s.showHelp = false
		}
	}
}

func (s *sessionView) toolbarGeometry(cx *el.Context) toolbarBox {
	width, _ := cx.ViewportSize()
	available := s.toolbarSpace(cx)
	// One strip avoids a multi-row slab over the remote desktop. Keep the
	// 44 dp targets, but remove the gaps and excess padding between them.
	const fullLength = 8*44 + 10 // toggle, seven actions, padding and border
	columns := 8
	size := f32.Pt(fullLength, 54)
	if (s.barEdge == toolbarLeft || s.barEdge == toolbarRight) && available.Y >= fullLength {
		columns = 1
		size = f32.Pt(54, fullLength)
	}
	collapsed := s.hideBar || s.autoHideBar
	scroll := size.X > available.X
	if scroll {
		size.X = max(0, available.X)
	}
	if collapsed {
		size = f32.Pt(48, 48)
	}
	anchor := s.barPosition
	if !s.barPlaced {
		anchor = f32.Pt(width/2, 12)
	}
	box := s.clampToolbar(cx, toolbarBox{at: f32.Pt(anchor.X-size.X/2, anchor.Y), size: size, columns: columns, collapsed: collapsed, scroll: scroll})
	if !s.barDrag.active {
		switch s.barEdge {
		case toolbarLeft:
			box.at.X = 12
		case toolbarRight:
			box.at.X = max(12, width-size.X-12)
		case toolbarTop:
			box.at.Y = 12
		case toolbarBottom:
			box.at.Y = available.Y + 12 - size.Y
		}
	}
	box = s.clampToolbar(cx, box)
	return box
}

// When collapsed, the key bar leaves just its keyboard launcher at the
// bottom-right. The expanded key bar owns the single collapse control.
func (s *sessionView) keyboardButton(cx *el.Context) el.Element {
	button := control().ID("session-keyboard").Name("Keyboard").Size(el.Dp(48)).Rounded(14).
		Center().Bg(colChrome).Border(1, theme.RGB(0x2E3034)).Shadow(theme.ElevationLg).
		CursorPointer().OnClick(func() {
		s.panel = ""
		s.introDismissed = true
		s.screen.setKeyboard(true)
	}).Child(icon(cx, "keyboard", 24, colOnChrome))
	return el.Div().Absolute().Right(12).Bottom(12).Child(button)
}

func (s *sessionView) toolbarSpace(cx *el.Context) f32.Point {
	width, height := cx.ViewportSize()
	if s.keyBarVisible() {
		height -= s.keyboardDockHeight(cx)
	} else {
		height -= 60 // leave the collapsed keyboard launcher unobstructed
	}
	return f32.Pt(width-24, height-24)
}

func (s *sessionView) clampToolbar(cx *el.Context, box toolbarBox) toolbarBox {
	space := s.toolbarSpace(cx)
	width, height := space.X+24, space.Y+24
	box.at.X = max(12, min(max(12, width-box.size.X-12), box.at.X))
	box.at.Y = max(12, min(max(12, height-box.size.Y-12), box.at.Y))
	return box
}

func (s *sessionView) dockToolbar(cx *el.Context, box toolbarBox) {
	space := s.toolbarSpace(cx)
	box.at = f32.Pt(s.barPosition.X-box.size.X/2, s.barPosition.Y)
	distances := [4]float32{box.at.Y, space.X + 24 - box.at.X - box.size.X, space.Y + 24 - box.at.Y - box.size.Y, box.at.X}
	edge := s.barEdge
	for next, distance := range distances {
		if distance < distances[edge] {
			edge = toolbarEdge(next)
		}
	}
	s.barEdge = edge
}

// The same four-dot handle toggles the toolbar and drags it in either state.
func (s *sessionView) toolbarHandle(cx *el.Context, box toolbarBox) el.Element {
	name, size := "Hide toolbar", float32(44)
	if box.collapsed {
		name, size = "Show toolbar", 48
	}
	button := control().ID("tb-toggle").Name(name).Size(el.Dp(size)).NoShrink().Rounded(11).Center().Cursor(pointer.CursorGrab).
		DragAccept(acceptToolbarDrag).OnDrag(s.dragToolbar(cx, box)).OnClick(func() {
		if !s.barDrag.active || !s.barDrag.moved {
			s.setToolbarHidden(!box.collapsed)
		}
	}).Child(el.Div().Disabled(true).Child(icon(cx, "toolbar", 24, colOnChrome)))
	if box.collapsed {
		button.Rounded(24).Bg(colChrome).Border(1, colChromeHi).Shadow(theme.ElevationLg)
	}
	return button
}

func (s *sessionView) floatingToolbar(cx *el.Context, box toolbarBox) el.Element {
	var content el.Element
	if box.collapsed {
		content = s.toolbarHandle(cx, box)
	} else {
		content = s.toolbar(cx, box)
	}
	return el.Div().Absolute().Left(box.at.X).Top(box.at.Y).Child(content)
}

func (s *sessionView) setToolbarHidden(hidden bool) {
	s.hideBar, s.panel = hidden, ""
	if hidden {
		s.showInfo = false
	}
	s.autoHideBar = false
	s.introDismissed = true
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
			s.barPosition, s.barPlaced = f32.Pt(box.at.X+box.size.X/2, box.at.Y), true
			s.panel = ""
			s.introDismissed = true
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
				if s.barDrag.moved {
					s.dockToolbar(cx, box)
				}
				s.barDrag.active = false
			}
		}
	}
}
