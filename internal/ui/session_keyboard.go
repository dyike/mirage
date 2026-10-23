package ui

import (
	"fmt"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

const (
	keyRowHeight          = 58
	commonKeyboardSymbols = "-_=+/\\.,:;"
	moreKeyboardSymbols   = "()[]{}<>\"'`~!@#$%^&*?|"
)

// Keep screen panning, information cards and draggable chrome in agreement
// with the actual dock, including either optional row.
func (s *sessionView) keyBarHeight() float32 {
	rows := 1
	if s.showNumbers {
		rows++
	}
	if s.showFn || s.showSymbols {
		rows++
	}
	return float32(rows * keyRowHeight)
}

// Leave room for the remote desktop after the native IME resizes the window.
// Keep the primary row pinned; optional rows scroll in the remaining space.
func (s *sessionView) keyboardDockHeight(cx *el.Context) float32 {
	_, height := cx.ViewportSize()
	rows := max(1, int((height-72)/keyRowHeight))
	return min(s.keyBarHeight(), float32(rows*keyRowHeight))
}

func (s *sessionView) extensionButton(cx *el.Context, id, label, ic string, selected bool, fn func()) el.Element {
	bg, fg, border := colChromeKey, colOnChrome, theme.RGB(0x34363B)
	if selected {
		bg, fg, border = theme.RGB(0xE9EEF8), theme.RGB(0x14305E), theme.RGB(0xE9EEF8)
	}
	caption := label
	switch label {
	case "Function keys":
		caption = "fn"
	case "Symbols":
		caption = "#+="
	case "Numbers":
		caption = "123"
	case "Input source":
		caption = "中/英"
	}
	var face el.Element = el.Text(caption).TextSize(14).Medium()
	if ic != "" {
		face = icon(cx, ic, 22, fg)
	}
	return el.Div().ID(id).Focusable(false).NoShrink().MinW(el.Dp(44)).H(el.Dp(44)).Px(10).
		Rounded(9).Bg(bg).Border(1, border).TextColor(fg).Center().CursorPointer().Name(label).Selected(selected).
		OnClick(func() { s.screen.focusKeyboard(); fn() }).Child(face)
}

func (s *sessionView) extensionKey(cx *el.Context, id, label string, sym uint32, modifier bool) el.Element {
	ic := ""
	if s.conn.Proto == connection.ProtocolMac {
		switch sym {
		case rfb.XKControlL:
			ic = "key-control"
		case rfb.XKAltL:
			ic = "key-option"
		}
	}
	return s.extensionButton(cx, id, label, ic, modifier && s.screen.latched(sym), func() {
		if modifier {
			s.screen.toggleLatch(sym)
		} else {
			s.screen.resetTextInput()
			s.screen.tap(sym)
		}
	})
}

func (s *sessionView) characterKey(cx *el.Context, ch rune) el.Element {
	label := string(ch)
	// Send directly to RFB, not through UIKit's marked-text buffer. typeText
	// also supplies Shift for ASCII symbols and consumes latched modifiers.
	return s.extensionButton(cx, fmt.Sprintf("k-char-%02x", ch), label, "", false, func() {
		s.screen.resetTextInput()
		s.screen.typeText(label)
	})
}

func keyboardRow(name string, keys el.Element, trailing ...el.Element) el.Element {
	row := el.Div().Name(name).Row().NoShrink().H(el.Dp(keyRowHeight)).Px(10).Gap(6).Bg(colChrome).Border(1, theme.RGB(0x2E3034)).
		Child(el.Div().Grow().ScrollX().Child(keys))
	return row.Child(trailing...)
}

// Start with one function row. Digits and punctuation are opt-in, and the
// optional symbol/Fn rows remain mutually exclusive to preserve screen space.
func (s *sessionView) keyBar(cx *el.Context) el.Element {
	newKeys := func() *el.DivEl { return el.Div().Row().H(el.Dp(keyRowHeight)).Gap(6) }
	column := el.Div().Name("Keyboard extensions")
	extra := el.Div()
	if s.showSymbols {
		keys := newKeys()
		for _, ch := range moreKeyboardSymbols {
			keys.Child(s.characterKey(cx, ch))
		}
		extra.Child(keyboardRow("More symbols", keys))
	} else if s.showFn {
		keys := newKeys()
		for index := range 12 {
			keys.Child(s.extensionKey(cx, fmt.Sprint("function-", index), fmt.Sprint("F", index+1), rfb.XKF1+uint32(index), false))
		}
		extra.Child(keyboardRow("Function key row", keys))
	}
	if s.showNumbers {
		characters := newKeys()
		for _, ch := range "1234567890" + commonKeyboardSymbols {
			characters.Child(s.characterKey(cx, ch))
		}
		symbols := s.extensionButton(cx, "k-symbols", "Symbols", "", s.showSymbols, func() {
			s.showSymbols, s.showFn = !s.showSymbols, false
		})
		extra.Child(keyboardRow("Numbers and symbols", characters, symbols))
	}
	if height := s.keyboardDockHeight(cx) - keyRowHeight; height > 0 {
		column.Child(el.Div().Name("Additional keyboard rows").H(el.Dp(height)).NoShrink().ScrollY().Child(extra))
	}
	keys := newKeys()
	key := func(id, label string, sym uint32, modifier bool) {
		keys.Child(s.extensionKey(cx, id, label, sym, modifier))
	}
	sep := func() { keys.Child(el.Div().W(el.Dp(1)).H(el.Dp(26)).Mx(4).Bg(theme.RGB(0x3A3C41))) }
	key("k-esc", "esc", rfb.XKEscape, false)
	key("k-tab", "tab", rfb.XKTab, false)
	sep()
	if s.conn.Proto == connection.ProtocolMac {
		key("k-ctrl", "Control", rfb.XKControlL, true)
		key("k-alt", "Option", rfb.XKAltL, true)
		key("k-cmd", "⌘", rfb.XKSuperL, true)
		key("k-shift", "⇧", rfb.XKShiftL, true)
	} else {
		key("k-ctrl", "Ctrl", rfb.XKControlL, true)
		key("k-alt", "Alt", rfb.XKAltL, true)
		key("k-cmd", "Super", rfb.XKSuperL, true)
		key("k-shift", "Shift", rfb.XKShiftL, true)
	}
	keys.Child(s.extensionButton(cx, "k-ime", "Input source", "", false, func() {
		s.screen.switchInput(s.conn.InputSwitchKey())
	}))
	sep()
	key("k-left", "←", rfb.XKLeft, false)
	key("k-up", "↑", rfb.XKUp, false)
	key("k-down", "↓", rfb.XKDown, false)
	key("k-right", "→", rfb.XKRight, false)
	sep()
	for _, nav := range []struct {
		label string
		sym   uint32
	}{
		{"Home", rfb.XKHome}, {"End", rfb.XKEnd}, {"PgUp", rfb.XKPageUp}, {"PgDn", rfb.XKPageDown}, {"Ins", rfb.XKInsert}, {"Del", rfb.XKDelete},
	} {
		key("k-"+nav.label, nav.label, nav.sym, false)
	}
	fn := s.extensionButton(cx, "k-fn", "Function keys", "", s.showFn, func() {
		s.showFn, s.showSymbols = !s.showFn, false
	})
	numbers := s.extensionButton(cx, "k-numbers", "Numbers", "", s.showNumbers, func() {
		s.showNumbers = !s.showNumbers
		if !s.showNumbers {
			s.showSymbols = false
		}
	})
	// Expand and collapse controls are pinned; scrolling long key rows never
	// hides the controls needed to change or close the dock.
	column.Child(keyboardRow("Modifier and navigation keys", keys, numbers, fn,
		control().ID("k-hide").NoShrink().Size(el.Dp(48)).Rounded(12).Bg(colChromeKey).Center().CursorPointer().Name("Hide keyboard").
			OnClick(func() { s.screen.setKeyboard(false) }).Child(icon(cx, "hidekbd", 24, colOnChrome)),
	))
	return column
}
