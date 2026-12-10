package ui

import (
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/el"
	"image/color"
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
		anchor = f32.Pt(width/2, 72+s.a.safeTop)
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
const (
	fabSize           = 44
	fabTuckedW        = 20
	fabTuckMargin     = 14
	keyboardFabBottom = 64
)

type floatingFabState struct {
	pos    f32.Point // top-left in dp
	placed bool
	tucked int // -1 left edge, 0 untucked, +1 right edge
	drag   toolbarDrag
}

func (s *sessionView) fabViewport(cx *el.Context, avoidKeyBar bool) (width, height float32) {
	width, height = cx.ViewportSize()
	if s.a.desktop && s.terminalView != nil {
		height = max(0, height-44) // Desktop SSH tab header sits above the session root
	}
	if !s.a.desktop && s.a.safeBottom > 0 {
		height = max(0, height-s.a.safeBottom)
	}
	if avoidKeyBar && s.keyBarVisible() {
		height = max(0, height-s.keyboardDockHeight(cx))
	}
	return width, height
}

func (s *sessionView) fabGeometry(cx *el.Context, f *floatingFabState, defaultBottomOffset float32, avoidKeyBar bool) (at, size f32.Point, tucked int) {
	width, height := s.fabViewport(cx, avoidKeyBar)
	tucked = f.tucked
	if !f.placed {
		// Default: tucked cleanly to the right edge, stacked vertically.
		tucked = 1
	}
	if tucked != 0 {
		size = f32.Pt(fabTuckedW, fabSize)
		y := max(0, height-size.Y-defaultBottomOffset)
		if f.placed {
			y = max(0, min(max(0, height-size.Y), f.pos.Y))
		}
		if tucked < 0 {
			return f32.Pt(0, y), size, tucked
		}
		return f32.Pt(max(0, width-size.X), y), size, tucked
	}
	size = f32.Pt(fabSize, fabSize)
	maxX, maxY := max(0, width-size.X), max(0, height-size.Y)
	return f32.Pt(max(0, min(maxX, f.pos.X)), max(0, min(maxY, f.pos.Y))), size, 0
}

func (s *sessionView) dragFab(cx *el.Context, f *floatingFabState, at f32.Point, avoidKeyBar bool) func(el.DragEvent) {
	return func(ev el.DragEvent) {
		p := f32.Pt(ev.X, ev.Y)
		switch ev.Kind {
		case el.DragStart:
			f.drag = toolbarDrag{active: true, grab: p}
			f.pos = at
			s.screen.cancelTouch()
		case el.DragMove, el.DragEnd:
			if !f.drag.active {
				return
			}
			delta := p.Sub(f.drag.grab)
			if !ev.Canceled && (f.drag.moved || delta.X*delta.X+delta.Y*delta.Y > 36) {
				f.drag.moved = true
				f.tucked = 0
				width, height := s.fabViewport(cx, avoidKeyBar)
				maxX, maxY := max(0, width-fabSize), max(0, height-fabSize)
				next := at.Add(delta)
				f.pos = f32.Pt(max(0, min(maxX, next.X)), max(0, min(maxY, next.Y)))
				f.placed = true
			}
			if ev.Kind == el.DragEnd {
				if f.drag.moved && !ev.Canceled {
					width, _ := s.fabViewport(cx, avoidKeyBar)
					if f.pos.X <= fabTuckMargin {
						f.tucked = -1
						f.pos.X = 0
					} else if f.pos.X >= max(0, width-fabSize)-fabTuckMargin {
						f.tucked = 1
						f.pos.X = max(0, width-fabSize)
					}
				}
				f.drag.active = false
			}
		}
	}
}

func (s *sessionView) fabElement(cx *el.Context, f *floatingFabState, id, name, glyph string, active, disabled bool, defaultBottomOffset float32, avoidKeyBar bool, faceName string, onClick func()) el.Element {
	at, size, tucked := s.fabGeometry(cx, f, defaultBottomOffset, avoidKeyBar)
	drag := s.dragFab(cx, f, at, avoidKeyBar)
	ink := colOnChrome
	if active {
		ink = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	} else if disabled {
		ink = colChromeDim
	}
	var face *el.DivEl
	if tucked != 0 {
		// Compact translucent edge handle that stays out of the way until tapped or dragged.
		face = el.Div().Disabled(true).W(el.Dp(fabTuckedW)).H(el.Dp(36)).Rounded(10).Center().
			Child(icon(cx, glyph, 13, ink))
	} else {
		face = el.Div().Disabled(true).Size(el.Dp(36)).Rounded(18).Center().
			Child(icon(cx, glyph, 20, ink))
	}
	if active {
		prominentGlass(face, colAccent)
	} else {
		darkGlass(face)
	}
	if faceName != "" {
		face.Name(faceName)
	}
	btn := control().ID(id).Name(name).W(el.Dp(size.X)).H(el.Dp(size.Y)).Center().Selected(active).
		CursorPointer().DragAccept(acceptToolbarDrag).OnDrag(drag).OnClick(func() {
		if f.drag.active && f.drag.moved {
			return
		}
		if !disabled && onClick != nil {
			onClick()
		}
	}).Child(face)

	wrap := el.Div().Absolute()
	if f.placed {
		wrap.Left(at.X).Top(at.Y)
	} else {
		bottom := defaultBottomOffset
		if avoidKeyBar && s.keyBarVisible() {
			bottom = s.keyboardDockHeight(cx) + 8
		}
		wrap.Right(0).Bottom(bottom)
	}
	return wrap.Child(btn)
}

func (s *sessionView) keyboardButton(cx *el.Context) el.Element {
	return s.fabElement(cx, &s.kbdFab, "session-keyboard", "Keyboard", "keyboard", false, false, keyboardFabBottom, false, "Keyboard button face", func() {
		s.panel = ""
		s.introDismissed = true
		s.keyboardCollapsed = false
		if t := s.terminalView; t != nil {
			t.hideKeyboard = false
			if s.a.desktop {
				t.focusRequested = true
			} else {
				t.showKeyboard = true
			}
			s.syncSSHKeyboard()
		} else if s.a.desktop {
			s.desktopKeys, s.hideBar = true, false
			s.screen.focusKeyboard()
		} else {
			s.screen.setKeyboard(true)
		}
	})
}

func (s *sessionView) microphoneLauncher(cx *el.Context) el.Element {
	if !s.hasMobileMicrophone() {
		return nil
	}
	label, active, click := s.microphoneAction()
	// Leave space below for the keyboard handle.
	return s.fabElement(cx, &s.micFab, "mobile-microphone", label, "mic", active, click == nil, keyboardFabBottom+fabSize+12, true, "", click)
}

func (s *sessionView) toolbarSpace(cx *el.Context) f32.Point {
	width, height := cx.ViewportSize()
	if !s.keyBarVisible() {
		height -= 60 // leave the collapsed keyboard launcher unobstructed
	} else {
		height -= s.keyboardDockHeight(cx)
	}
	return f32.Pt(width-24, height-24)
}

// floatingChromeInset is the height the mobile floating top chrome owns. The
// toolbar keeps clear of it so taps on the toolbar are never swallowed by the
// session bar painted above it.
func (s *sessionView) floatingChromeInset() float32 {
	if s.a.desktop {
		return 12
	}
	return 4 + s.a.safeTop + 38 + 6
}

func (s *sessionView) clampToolbar(cx *el.Context, box toolbarBox) toolbarBox {
	space := s.toolbarSpace(cx)
	width, height := space.X+24, space.Y+24
	top := s.floatingChromeInset()
	box.at.X = max(0, min(max(0, width-box.size.X), box.at.X))
	box.at.Y = max(top, min(max(top, height-box.size.Y-12), box.at.Y))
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
		darkGlass(face.Name("Toolbar button face").Rounded(18))
	}
	return button.Child(face)
}

func (s *sessionView) floatingToolbar(cx *el.Context, box toolbarBox) el.Element {
	if box.collapsed {
		return el.Div().Absolute().Left(box.at.X).Top(box.at.Y).Child(s.toolbarHandle(cx, box))
	}
	if !s.a.desktop {
		return s.mobileControlCenter(cx)
	}
	return el.Div().Absolute().Left(box.at.X).Top(box.at.Y).Child(s.toolbar(cx, box))
}

func (s *sessionView) setToolbarHidden(hidden bool) {
	s.hideBar, s.panel = hidden, ""
	if hidden {
		s.showInfo, s.showHelp = false, false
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
