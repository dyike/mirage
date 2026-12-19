package ui

import (
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/el"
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

func (s *sessionView) toolbarGeometry(cx *el.Context, collapsed bool) toolbarBox {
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
			box.at.X = fabEdgeInset + s.a.safeLeft
		case toolbarRight:
			box.at.X = max(fabEdgeInset+s.a.safeLeft, width-fabEdgeInset-s.a.safeRight-size.X)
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
	fabEdgeInset      = 0 // 44dp touch target already gives the 34dp orb a 5dp visual margin from the edge
	fabFaceWidth      = 34
	fabFaceHeight     = 34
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

// All positions are top-left coordinates of the full touch target, including
// while it is being dragged. The session pager captures the whole bottom strip.
func (s *sessionView) fabPosition(cx *el.Context, f *floatingFabState, defaultBottomOffset float32, avoidKeyBar bool) (at, lo, hi f32.Point) {
	width, height := s.fabViewport(cx, avoidKeyBar)
	left, right, top, bottom := float32(fabEdgeInset), float32(fabEdgeInset), float32(fabEdgeInset), float32(fabEdgeInset)
	if !s.a.desktop {
		left += s.a.safeLeft
		right += s.a.safeRight
		top = s.floatingChromeInset()
		if !avoidKeyBar || !s.keyBarVisible() || len(s.a.allSessions()) > 1 {
			bottom += sessionPagerInset + sessionPagerHeight
		}
	} else if s.terminalView != nil {
		width -= s.a.lib.sessionSidebarExtent(cx, width)
	}

	hi = f32.Pt(max(0, width-right-fabSize), max(0, height-bottom-fabSize))
	lo = f32.Pt(min(left, hi.X), min(top, hi.Y))
	at = f.pos
	if !f.placed {
		at = f32.Pt(hi.X, height-defaultBottomOffset-fabSize)
		if avoidKeyBar && s.keyBarVisible() {
			at.Y = hi.Y
		}
	} else if f.tucked < 0 {
		at.X = lo.X
	} else if f.tucked > 0 {
		at.X = hi.X
	}
	return clampFab(at, lo, hi), lo, hi
}

func clampFab(at, lo, hi f32.Point) f32.Point {
	return f32.Pt(max(lo.X, min(hi.X, at.X)), max(lo.Y, min(hi.Y, at.Y)))
}

func (s *sessionView) dragFloating(f *floatingFabState, at, lo, hi f32.Point, tuck bool) func(el.DragEvent) {
	return func(ev el.DragEvent) {
		p := f32.Pt(ev.X, ev.Y)
		switch ev.Kind {
		case el.DragStart:
			f.drag = toolbarDrag{active: true, grab: p}
			s.screen.cancelTouch()
		case el.DragMove, el.DragEnd:
			if !f.drag.active {
				return
			}
			delta := p.Sub(f.drag.grab)
			if !ev.Canceled && (f.drag.moved || delta.X*delta.X+delta.Y*delta.Y > 36) {
				f.drag.moved, f.placed, f.tucked = true, true, 0
				f.pos = clampFab(at.Add(delta), lo, hi)
			}
			if ev.Kind == el.DragEnd {
				if tuck && f.drag.moved && !ev.Canceled {
					if f.pos.X <= lo.X+fabTuckMargin {
						f.tucked = -1
					} else if f.pos.X >= hi.X-fabTuckMargin {
						f.tucked = 1
					}
				}
				f.drag.active = false
			}
		}
	}
}

func (s *sessionView) fabElement(cx *el.Context, f *floatingFabState, id, name, glyph string, active, disabled bool, defaultBottomOffset float32, avoidKeyBar bool, faceName string, onClick func()) el.Element {
	at, lo, hi := s.fabPosition(cx, f, defaultBottomOffset, avoidKeyBar)
	ink := colOnChrome
	if disabled {
		ink = colChromeDim
	}
	face := el.Div().Disabled(true).W(el.Dp(fabFaceWidth)).H(el.Dp(fabFaceHeight)).Rounded(fabFaceHeight / 2).Center().
		Child(icon(cx, glyph, 18, ink))
	if active {
		prominentGlass(face, colAccent)
	} else {
		darkGlass(face)
	}
	if faceName != "" {
		face.Name(faceName)
	}
	btn := control().ID(id).Name(name).Size(el.Dp(fabSize)).Center().Selected(active).CursorPointer().
		DragAccept(acceptToolbarDrag).OnDrag(s.dragFloating(f, at, lo, hi, true)).OnClick(func() {
		if !(f.drag.active && f.drag.moved) && !disabled && onClick != nil {
			onClick()
		}
	}).Child(face)
	return el.Div().Absolute().Left(at.X).Top(at.Y).Child(btn)
}

func (s *sessionView) keyboardButton(cx *el.Context) el.Element {
	return s.fabElement(cx, &s.kbdFab, "session-keyboard", "Keyboard", "keyboard-keys", false, false, keyboardFabBottom, false, "Keyboard button face", func() {
		if s.a.hardwareKeyboard != nil && s.a.hardwareKeyboard() {
			s.specialKeys, s.keyboardCollapsed = true, false
			s.panel = ""
			s.introDismissed = true
			return
		}
		s.openSessionKeyboard()
	})
}

func (s *sessionView) openSessionKeyboard() {
	s.specialKeys = false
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
	if box.collapsed && !s.a.desktop {
		return button.Child(sessionGlassFace(cx, "sliders", 34, 17).Disabled(true).Name("Toolbar button face"))
	}
	face := el.Div().Disabled(true).Size(el.Dp(sessionControlSize)).Center().Child(icon(cx, "toolbar", 20, colOnChrome))
	if box.collapsed {
		darkGlass(face.Name("Toolbar button face").Rounded(18))
	}
	return button.Child(face)
}

func (s *sessionView) floatingToolbar(cx *el.Context, box toolbarBox) el.Element {
	return el.Div().Absolute().Left(box.at.X).Top(box.at.Y).Child(s.toolbarHandle(cx, box))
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
