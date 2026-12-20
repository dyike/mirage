package ui

import (
	"runtime"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

const (
	sessionControlSize    = 36
	keyRowHeight          = 52
	commonKeyboardSymbols = "/\\-_|~.,:;=+"
	moreKeyboardSymbols   = "()[]{}<>\"'`!@#$%^&*?"
)

func (s *sessionView) keyBarVisible() bool {
	// The accessory can stay open independently of the system keyboard.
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
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		// Keep 4dp top/bottom breathing room inside the 44dp accessory row so
		// active/latched button highlights never collide with the bar borders.
		return dockTouchSize - 8, dockTouchSize
	}
	if width < 600 {
		return 42, 50
	}
	return dockTouchSize, keyRowHeight
}

// dockMetrics returns the key button and row heights, scaled by the user's
// Keyboard Height preference (compact / standard / tall) for comfortable thumb taps.
func (s *sessionView) dockMetrics(width float32) (button, row float32) {
	button, row = keyboardDockMetrics(width)
	if s == nil || s.a == nil || s.a.store == nil || s.a.desktop {
		return button, row
	}
	switch s.a.store.PreferencesSnapshot().KeyboardBottomOffset {
	case "low":
		return 32, 38
	case "high":
		return 46, 56
	default:
		return button, row
	}
}

// Leave room for the remote desktop after the native IME resizes the window.
// Keep the primary row pinned; optional rows scroll in the remaining space.
func (s *sessionView) keyboardDockHeight(cx *el.Context) float32 {
	width, height := cx.ViewportSize()
	if s.functionKeysFloat() {
		_, height = s.fabViewport(cx, false)
	}
	_, rowHeight := s.dockMetrics(width)
	// Reserve 36 dp of canvas above the dock during normal typing so landscape
	// phones with an open soft keyboard (~140-165 dp remaining) can still show
	// an expanded layer 2; keep 64 dp when an overlay panel/guide is open.
	clearance := float32(36)
	if s.showHelp || s.showInfo || s.panel != "" {
		clearance = 64
	}
	rows := max(1, int((height-clearance)/rowHeight))
	if s.specialKeys {
		return min(3*rowHeight, max(rowHeight, height*0.5))
	}
	wanted := s.keyBarHeight() / keyRowHeight * rowHeight
	if s.twoRowDock(cx) {
		if s.singleKeyRow(cx) {
			return rowHeight
		}
		wanted = min(wanted, 2*rowHeight)
	}
	return min(wanted, float32(rows)*rowHeight)
}

// Use the window before the IME reduced its height. In particular, typing
// on a portrait iPad can leave an area wider than it is tall.
func (s *sessionView) twoRowDock(cx *el.Context) bool {
	if s.a.desktop {
		return false
	}
	w, h := cx.ViewportSize()
	if compactDockPages(w, h) {
		return true
	}
	if s.dockViewport.X == w {
		h = max(h, s.dockViewport.Y)
	}
	if s.a.unobscuredCanvas != nil {
		native := s.a.unobscuredCanvas()
		scale := cx.PixelScale()
		if native.X == int((w-s.a.safeLeft-s.a.safeRight)*scale+0.5) {
			h = max(h, float32(native.Y)/scale)
		}
	}
	return w > h
}

// Switch pages instead of stacking rows when the IME would leave less
// than 80dp of visible content above two rows.
func (s *sessionView) singleKeyRow(cx *el.Context) bool {
	w, h := cx.ViewportSize()
	_, row := s.dockMetrics(w)
	return compactDockPages(w, h) && h-s.a.safeBottom < 2*row+80 && s.overlayKeys() && !s.specialKeys
}

// In a short landscape IME viewport the layer picker and its keys share one row.
func compactDockPages(width, height float32) bool {
	return width > height && height < 260
}

func (s *sessionView) dockBottomPadding() float32 {
	if s.a.desktop {
		return 0
	}
	return s.a.safeBottom
}

func (s *sessionView) functionKeysFloat() bool {
	if s.a.desktop {
		return false
	}
	if s.terminalView != nil {
		return !s.terminalView.keyboard
	}
	return !s.screen.keyboard
}

type sshKeyboardState struct {
	initialized   bool
	collapsed     bool
	softKeyboard  bool
	showExtra     bool
	showShortcuts bool
	showNumbers   bool
	showSymbols   bool
	showFn        bool
	showMore      bool
}

func isSSHSession(s *sessionView) bool {
	return s != nil && (s.conn.Proto == connection.ProtocolSSH || s.terminalView != nil)
}

func (a *App) saveSSHKeyboard(s *sessionView) {
	if !isSSHSession(s) || s.specialKeys {
		return
	}
	soft := false
	if t := s.terminalView; t != nil {
		soft = (t.keyboard || t.showKeyboard) && !t.hideKeyboard
	}
	if s.keyboardCollapsed {
		soft = false
	}
	a.sshKeyboard = sshKeyboardState{
		initialized:   true,
		collapsed:     s.keyboardCollapsed,
		softKeyboard:  soft,
		showExtra:     s.showExtra,
		showShortcuts: s.showShortcuts,
		showNumbers:   s.showNumbers,
		showSymbols:   s.showSymbols,
		showFn:        s.showFn,
		showMore:      s.showMore,
	}
}

func (a *App) applySSHKeyboard(s *sessionView) {
	if !isSSHSession(s) {
		return
	}
	if !a.sshKeyboard.initialized {
		a.saveSSHKeyboard(s)
		return
	}
	st := a.sshKeyboard
	s.specialKeys = false
	s.keyboardCollapsed = st.collapsed
	s.showExtra = st.showExtra
	s.showShortcuts = st.showShortcuts
	s.showNumbers = st.showNumbers
	s.showSymbols = st.showSymbols
	s.showFn = st.showFn
	s.showMore = st.showMore
	if st.collapsed {
		s.dockViewport = f32.Point{}
	}
	if t := s.terminalView; t != nil {
		wantSoft := !a.desktop && !st.collapsed && st.softKeyboard
		wasSoft := t.keyboard || t.showKeyboard
		t.keyboard = wantSoft
		t.showKeyboard = wantSoft
		t.hideKeyboard = !wantSoft && wasSoft
		if a.desktop || !st.collapsed {
			t.focusRequested = true
		}
	}
}

func (s *sessionView) syncSSHKeyboard() {
	if s == nil || s.a == nil || !isSSHSession(s) {
		return
	}
	s.a.saveSSHKeyboard(s)
	for _, tab := range s.a.sshTabList() {
		if tab != s {
			s.a.applySSHKeyboard(tab)
		}
	}
}

func (s *sessionView) collapseKeyboardDock() {
	s.cancelDockPress()
	s.dockIdle = false
	s.dockMove = floatingFabState{}
	s.keyboardCollapsed = true
	s.specialKeys = false
	s.dockViewport = f32.Point{}
	s.desktopKeys = false
	s.showExtra, s.showNumbers, s.showSymbols, s.showFn, s.showMore, s.showShortcuts = false, false, false, false, false, false
	if t := s.terminalView; t != nil {
		t.resetDockModifiers()
		t.keyboard = false
		t.showKeyboard = false
		t.hideKeyboard = true
	} else {
		s.screen.releaseLatched()
		s.screen.setKeyboard(false)
	}
	s.syncSSHKeyboard()
}
