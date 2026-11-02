package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
)

const (
	sessionControlSize    = 36
	keyRowHeight          = 44
	commonKeyboardSymbols = "/\\-_|~.,:;=+"
	moreKeyboardSymbols   = "()[]{}<>\"'`!@#$%^&*?"
)

func (s *sessionView) keyBarVisible() bool { return s.screen.keyBarPinned || s.screen.keyboard }

func (s *sessionView) setKeyBarPinned(pinned bool) {
	prefs := s.a.store.Preferences()
	prefs.KeyBarPinned = pinned
	if err := s.a.store.SetPreferences(prefs); err != nil {
		s.report("Couldn't save key bar preference: " + err.Error())
		return
	}
	s.screen.keyBarPinned = pinned
}

// Keep screen panning, information cards and draggable chrome in agreement
// with the actual dock, including either optional row.
func (s *sessionView) keyBarHeight() float32 {
	if s.showNumbers || s.showSymbols || s.showFn || s.showMore {
		return 2 * keyRowHeight
	}
	return keyRowHeight
}

// Leave room for the remote desktop after the native IME resizes the window.
// Keep the primary row pinned; optional rows scroll in the remaining space.
func (s *sessionView) keyboardDockHeight(cx *el.Context) float32 {
	_, height := cx.ViewportSize()
	rows := max(1, int((height-72)/keyRowHeight))
	return min(s.keyBarHeight(), float32(rows*keyRowHeight))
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
