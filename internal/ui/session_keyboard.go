package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
)

const (
	sessionControlSize    = 36
	keyRowHeight          = 52
	commonKeyboardSymbols = "/\\-_|~.,:;=+"
	moreKeyboardSymbols   = "()[]{}<>\"'`!@#$%^&*?"
)

func (s *sessionView) keyBarVisible() bool {
	// Closing the system keyboard leaves the function keys visible until the
	// user explicitly collapses the dock.
	return !s.keyboardCollapsed
}

func (s *sessionView) setKeyBarPinned(pinned bool) {
	prefs := s.a.store.Preferences()
	prefs.KeyBarPinned = pinned
	if err := s.a.store.SetPreferences(prefs); err != nil {
		s.report("Couldn't save key bar preference: " + err.Error())
		return
	}
	s.screen.keyBarPinned = pinned
	// Preserve the explicit unpin action for existing keyboard layouts.
	if !pinned && !s.screen.keyboard {
		s.collapseKeyboardDock()
	}
}

// Keep screen panning, information cards and draggable chrome in agreement
// with the actual dock, including either optional row.
func (s *sessionView) keyBarHeight() float32 {
	rows := 1
	if s.showExtra {
		rows++
	}
	if s.showShortcuts || s.showNumbers || s.showSymbols || s.showFn || s.showMore {
		rows++
	}
	return float32(rows) * keyRowHeight
}

// Phone keys follow the proportions of a ten-column system keyboard.
// Wider windows retain tablet sizing.
func keyboardDockMetrics(width float32) (button, row float32) {
	if width < 600 {
		return 42, 50
	}
	return dockTouchSize, keyRowHeight
}

// Leave room for the remote desktop after the native IME resizes the window.
// Keep the primary row pinned; optional rows scroll in the remaining space.
func (s *sessionView) keyboardDockHeight(cx *el.Context) float32 {
	width, height := cx.ViewportSize()
	if s.functionKeysFloat() {
		width = floatingKeysWidth(width)
		_, height = s.fabViewport(cx, false)
		height -= 2 * keyPanelMargin
	}
	_, rowHeight := keyboardDockMetrics(width)
	// Reserve 36 dp of canvas above the dock during normal typing so landscape
	// phones with an open soft keyboard (~140-165 dp remaining) can still show
	// an expanded layer 2; keep 64 dp when an overlay panel/guide is open.
	clearance := float32(36)
	if s.showHelp || s.showInfo || s.panel != "" {
		clearance = 64
	}
	rows := max(1, int((height-clearance)/rowHeight))
	wanted := s.keyBarHeight() / keyRowHeight * rowHeight
	return min(wanted, float32(rows)*rowHeight)
}

// Shared by remote desktop and SSH keyboard docks.
func keyboardExtensionButton(cx *el.Context, id, label, caption, ic string, selected bool, fn func()) el.Element {
	bg, fg := colChromeKey, colOnChrome
	if selected {
		bg, fg = theme.RGB(0xE9EEF8), theme.RGB(0x14305E)
	}
	var face el.Element = el.Text(caption).TextSize(12).Medium()
	if ic != "" {
		face = icon(cx, ic, 18, fg)
	}
	return el.Div().ID(id).Focusable(false).NoShrink().MinW(el.Dp(sessionControlSize)).H(el.Dp(sessionControlSize)).Px(6).
		Rounded(7).Bg(bg).TextColor(fg).Center().CursorPointer().Name(label).Selected(selected).
		OnClick(fn).Child(face)
}

func (s *sessionView) keyBar(cx *el.Context) el.Element { return s.keyboardDock(cx) }

func (s *sessionView) functionKeysFloat() bool {
	if s.a.desktop {
		return false
	}
	if s.terminalView != nil {
		return !s.terminalView.keyboard
	}
	return !s.screen.keyboard
}

func (s *sessionView) collapseKeyboardDock() {
	s.stopDockRepeat()
	s.dockPressedID = ""
	s.dockRepeatedID = ""
	s.keyboardCollapsed = true
	s.desktopKeys = false
	s.showExtra, s.showNumbers, s.showSymbols, s.showFn, s.showMore, s.showShortcuts = false, false, false, false, false, false
	if t := s.terminalView; t != nil {
		t.ctrl, t.auxiliaryMods, t.lockedMods = false, 0, 0
		clear(t.modLastTap)
		t.showKeyboard = false
		t.hideKeyboard = true
	} else {
		s.screen.releaseLatched()
		s.screen.setKeyboard(false)
	}
}
