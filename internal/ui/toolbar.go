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
	toolbarThickness = sessionControlSize + 8
	toolbarLength    = 9*sessionControlSize + 8
)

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
		if space.Y < toolbarThickness {
			s.showHelp = false
		}
	}
}

func (s *sessionView) toolbarGeometry(cx *el.Context) toolbarBox {
	width, _ := cx.ViewportSize()
	available := s.toolbarSpace(cx)
	// The toggle and actions share the keyboard's compact sizing.
	columns := 9
	length := float32(toolbarLength)
	if !s.a.desktop && s.a.enterPiP != nil {
		columns++
		length += sessionControlSize
	}
	if s.hasRemoteNavigation() {
		columns -= 2
		length -= 2 * sessionControlSize
	}
	size := f32.Pt(length, toolbarThickness)
	if (s.barEdge == toolbarLeft || s.barEdge == toolbarRight) && available.Y >= length {
		columns = 1
		size = f32.Pt(toolbarThickness, length)
	}
	collapsed := s.hideBar || s.autoHideBar
	scroll := size.X > available.X
	if scroll {
		size.X = max(0, available.X)
	}
	if collapsed {
		size = f32.Pt(44, 44)
	}
	anchor := s.barPosition
	if !s.barPlaced {
		anchor = f32.Pt(width/2, 72)
	}
	box := s.clampToolbar(cx, toolbarBox{at: f32.Pt(anchor.X-size.X/2, anchor.Y), size: size, columns: columns, collapsed: collapsed, scroll: scroll})
	if !s.barDrag.active {
		switch s.barEdge {
		case toolbarLeft:
			box.at.X = 12
		case toolbarRight:
			box.at.X = max(12, width-size.X)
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
func (s *sessionView) keyboardButtonGeometry(cx *el.Context) (at, size f32.Point) {
	width, height := cx.ViewportSize()
	if s.terminalView != nil {
		height = max(0, height-44) // SSH tab header sits above the session root
	}
	rowW := float32(44)
	if s.hasMobileMicrophone() {
		rowW += 44
	}
	size = f32.Pt(rowW, 44)
	maxX, maxY := max(0, width-size.X), max(0, height-size.Y)
	if !s.kbdButtonPlaced {
		return f32.Pt(maxX, maxY), size
	}
	return f32.Pt(max(0, min(maxX, s.kbdButtonPos.X)), max(0, min(maxY, s.kbdButtonPos.Y))), size
}

func (s *sessionView) dragKeyboardButton(cx *el.Context, at, size f32.Point) func(el.DragEvent) {
	return func(ev el.DragEvent) {
		p := f32.Pt(ev.X, ev.Y)
		switch ev.Kind {
		case el.DragStart:
			s.kbdButtonDrag = toolbarDrag{active: true, grab: p}
			s.kbdButtonPos, s.kbdButtonPlaced = at, true
			s.screen.cancelTouch()
		case el.DragMove, el.DragEnd:
			if !s.kbdButtonDrag.active {
				return
			}
			delta := p.Sub(s.kbdButtonDrag.grab)
			if !ev.Canceled && (s.kbdButtonDrag.moved || delta.X*delta.X+delta.Y*delta.Y > 36) {
				s.kbdButtonDrag.moved = true
				width, height := cx.ViewportSize()
				if s.terminalView != nil {
					height = max(0, height-44)
				}
				maxX, maxY := max(0, width-size.X), max(0, height-size.Y)
				next := at.Add(delta)
				s.kbdButtonPos = f32.Pt(max(0, min(maxX, next.X)), max(0, min(maxY, next.Y)))
				s.kbdButtonPlaced = true
			}
			if ev.Kind == el.DragEnd {
				s.kbdButtonDrag.active = false
			}
		}
	}
}

func (s *sessionView) keyboardButton(cx *el.Context) el.Element {
	at, size := s.keyboardButtonGeometry(cx)
	drag := s.dragKeyboardButton(cx, at, size)
	button := control().ID("session-keyboard").Name("Keyboard").Size(el.Dp(44)).Center().
		CursorPointer().DragAccept(acceptToolbarDrag).OnDrag(drag).OnClick(func() {
		if s.kbdButtonDrag.active && s.kbdButtonDrag.moved {
			return
		}
		s.panel = ""
		s.introDismissed = true
		s.keyboardCollapsed = false
		if t := s.terminalView; t != nil {
			t.showKeyboard = true
		} else {
			s.screen.setKeyboard(true)
		}
	}).Child(el.Div().Disabled(true).Name("Keyboard button face").Size(el.Dp(36)).Rounded(10).Center().
		Bg(colChrome).Border(1, theme.RGB(0x2E3034)).Shadow(theme.ElevationSm).
		Child(icon(cx, "keyboard", 20, colOnChrome)))
	row := el.Div().Absolute().Row()
	if s.kbdButtonPlaced {
		row.Left(at.X).Top(at.Y)
	} else {
		row.Right(0).Bottom(0)
	}
	if s.hasMobileMicrophone() {
		mic := s.mobileMicrophoneButton(cx)
		if d, ok := mic.(*el.DivEl); ok {
			d.DragAccept(acceptToolbarDrag).OnDrag(drag)
		}
		row.Child(mic)
	}
	return row.Child(button)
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
	box.at.X = max(0, min(max(0, width-box.size.X), box.at.X))
	box.at.Y = max(12, min(max(12, height-box.size.Y-12), box.at.Y))
	// Keep the session orb clear of a toolbar docked at the right edge.
	if box.at.X+box.size.X > width-48 || box.at.X < 48 {
		box.at.Y = max(48, box.at.Y)
	}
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
	name, size := "Hide toolbar", float32(sessionControlSize)
	if box.collapsed {
		name, size = "Show toolbar", 44
	}
	button := control().ID("tb-toggle").Name(name).Size(el.Dp(size)).NoShrink().Rounded(8).Center().Cursor(pointer.CursorGrab).
		DragAccept(acceptToolbarDrag).OnDrag(s.dragToolbar(cx, box)).OnClick(func() {
		if !s.barDrag.active || !s.barDrag.moved {
			s.setToolbarHidden(!box.collapsed)
		}
	})
	face := el.Div().Disabled(true).Size(el.Dp(sessionControlSize)).Center().Child(icon(cx, "toolbar", 20, colOnChrome))
	if box.collapsed {
		face.Name("Toolbar button face").Rounded(10).Bg(colChrome).Border(1, colChromeHi).Shadow(theme.ElevationSm)
	}
	return button.Child(face)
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
