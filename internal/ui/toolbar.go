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
		s.autoHideBar = space.X < 336 || space.Y < 180
		if s.autoHideBar {
			s.panel = ""
		}
	}
}

func (s *sessionView) toolbarGeometry(cx *el.Context) toolbarBox {
	width, _ := cx.ViewportSize()
	available := s.toolbarSpace(cx)
	columns := 7
	if s.barEdge == toolbarLeft || s.barEdge == toolbarRight {
		verticalSpace := available.Y
		if s.barEdge == toolbarLeft {
			verticalSpace -= 64
		}
		rows := max(1, min(7, int((verticalSpace-10)/46)))
		columns = (7 + rows - 1) / rows
	}
	columns = min(columns, max(1, int((available.X-10)/46)))
	for columns < 7 && float32(((7+columns-1)/columns)*46+10) > available.Y && float32((columns+1)*46+10) <= available.X {
		columns++
	}
	rows := (7 + columns - 1) / columns
	size := f32.Pt(float32(columns*46+10), float32(rows*46+10))
	collapsed := s.hideBar || s.autoHideBar
	scroll := size.X > available.X || size.Y > available.Y
	if scroll {
		// A very short/narrow window cannot fit a multi-row toolbar. Keep
		// its grip and hide button pinned around horizontally scrolling tools.
		size = f32.Pt(min(332, available.X), 56)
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
			box.at.X, box.at.Y = 12, max(76, box.at.Y)
		case toolbarRight:
			box.at.X = max(12, width-size.X-12)
		case toolbarTop:
			box.at.Y = 12
			if box.at.X < 76 {
				box.at.Y = 76
			}
		case toolbarBottom:
			box.at.Y = available.Y + 12 - size.Y
		}
	}
	box = s.clampToolbar(cx, box)
	if !s.barDrag.active && box.at.X < 72 && box.at.Y < 72 {
		if box.collapsed {
			box.at.X = width - 60
		} else if box.size.Y+64 <= available.Y {
			box.at.Y = 76
		} else {
			// Leave the information toggle accessible even when there is no
			// room for another row below it.
			box.scroll = true
			box.size = f32.Pt(min(332, available.X-64), 56)
			box.at = f32.Pt(76, 12)
		}
	}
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
		s.showNumbers, s.showSymbols, s.showFn = false, false, false
		s.screen.setKeyboard(true)
	}).Child(icon(cx, "keyboard", 24, colOnChrome))
	return el.Div().Absolute().Right(12).Bottom(12).Child(button)
}

func (s *sessionView) toolbarSpace(cx *el.Context) f32.Point {
	width, height := cx.ViewportSize()
	if s.screen.keyboard {
		height -= s.keyBarHeight()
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

func (s *sessionView) floatingToolbar(cx *el.Context, box toolbarBox) el.Element {
	var content el.Element
	if box.collapsed {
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
