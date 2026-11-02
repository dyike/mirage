package ui

import (
	"fmt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

// One layout and expansion state for SSH and remote desktops. Only input
// delivery and the platform keyboard boundary are protocol-specific.
type dockKey struct {
	name, face string
	terminal   rune
	remote     uint32
	modifier   bool
}

var dockCommon = []dockKey{
	{"Escape", "Esc", uv.KeyEscape, rfb.XKEscape, false},
	{"Tab", "Tab", uv.KeyTab, rfb.XKTab, false},
	{"Control", "Ctrl", 0, rfb.XKControlL, true},
	{"Left arrow", "←", uv.KeyLeft, rfb.XKLeft, false},
	{"Down arrow", "↓", uv.KeyDown, rfb.XKDown, false},
	{"Up arrow", "↑", uv.KeyUp, rfb.XKUp, false},
	{"Right arrow", "→", uv.KeyRight, rfb.XKRight, false},
}
var dockNavigation = []dockKey{
	{"Enter", "↵", uv.KeyEnter, rfb.XKReturn, false},
	{"Backspace", "⌫", uv.KeyBackspace, rfb.XKBackSpace, false},
	{"Home", "Home", uv.KeyHome, rfb.XKHome, false},
	{"End", "End", uv.KeyEnd, rfb.XKEnd, false},
	{"Page up", "PgUp", uv.KeyPgUp, rfb.XKPageUp, false},
	{"Page down", "PgDn", uv.KeyPgDown, rfb.XKPageDown, false},
	{"Insert", "Ins", uv.KeyInsert, rfb.XKInsert, false},
	{"Delete", "Del", uv.KeyDelete, rfb.XKDelete, false},
}

func (s *sessionView) focusDock() {
	if s.terminalView != nil {
		s.terminalView.focusRequested = true
	} else {
		s.screen.focusKeyboard()
	}
}
func (s *sessionView) toggleDockPage(page string) {
	on := map[string]bool{"numbers": s.showNumbers, "symbols": s.showSymbols, "fn": s.showFn, "more": s.showMore}[page]
	s.showNumbers, s.showSymbols, s.showFn, s.showMore = false, false, false, false
	if !on {
		switch page {
		case "numbers":
			s.showNumbers = true
		case "symbols":
			s.showSymbols = true
		case "fn":
			s.showFn = true
		case "more":
			s.showMore = true
		}
	}
	s.focusDock()
}
func (s *sessionView) sendDockKey(k dockKey) {
	s.focusDock()
	if t := s.terminalView; t != nil {
		if k.modifier {
			if k.remote == rfb.XKControlL {
				t.ctrl = !t.ctrl
			} else {
				t.auxiliaryMods ^= dockModifier(k.remote)
			}
		} else {
			t.sendAuxiliaryKey(k.terminal)
		}
		return
	}
	if k.modifier {
		s.screen.toggleLatch(k.remote)
	} else {
		s.screen.resetTextInput()
		s.screen.tap(k.remote)
	}
}
func (s *sessionView) dockLatched(k dockKey) bool {
	if !k.modifier {
		return false
	}
	if s.terminalView != nil {
		return s.terminalView.dockModifiers()&dockModifier(k.remote) != 0
	}
	return s.screen.latched(k.remote)
}
func (s *sessionView) keyboardDock(cx *el.Context) el.Element {
	width, _ := cx.ViewportSize()
	compact := false
	keyWidth := min(float32(36), max(float32(24), (width-30)/12))
	button := func(name, face, glyph string, on bool, fn func()) el.Element {
		if !compact && s.showNumbers && len([]rune(name)) == 1 {
			w := min(float32(36), max(float32(24), (width-70)/10))
			return control().Name(name).W(el.Dp(w)).H(el.Dp(36)).NoShrink().Rounded(7).Bg(colChromeKey).TextColor(colOnChrome).Center().OnClick(func() { s.focusDock(); fn() }).Child(el.Text(face).TextSize(12))
		}
		if !compact {
			return keyboardExtensionButton(cx, "dock-"+name, name, face, glyph, on, func() { s.focusDock(); fn() })
		}
		bg, fg := colChromeKey, colOnChrome
		if on {
			bg, fg = colOnChrome, colChrome
		}
		var content el.Element = el.Text(face).TextSize(11).Medium()
		if glyph != "" {
			content = icon(cx, glyph, 16, fg)
		}
		if name == "Keyboard" || name == "Hide keyboard" {
			content = el.Div().Name("Keyboard button face").W(el.Dp(keyWidth)).H(el.Dp(36)).Center().Child(content)
		}
		return control().ID("dock-" + name).Name(name).W(el.Dp(keyWidth)).H(el.Dp(36)).NoShrink().Rounded(6).Bg(bg).TextColor(fg).Center().Selected(on).OnClick(func() { s.focusDock(); fn() }).Child(content)
	}
	keyButton := func(k dockKey) el.Element {
		glyph := ""
		switch k.remote {
		case rfb.XKReturn:
			glyph = "key-enter"
		case rfb.XKBackSpace:
			glyph = "key-backspace"
		case rfb.XKShiftL:
			glyph = "key-shift"
		case rfb.XKSuperL:
			glyph = "key-command"
		}
		if s.terminalView == nil && s.conn.Proto == connection.ProtocolMac {
			switch k.remote {
			case rfb.XKAltL:
				k.name, k.face, glyph = "Option", "⌥", "key-option"
			case rfb.XKSuperL:
				k.name, k.face = "⌘", "⌘"
			case rfb.XKControlL:
				glyph = "key-control"
			}
		}
		return button(k.name, k.face, glyph, s.dockLatched(k), func() { s.sendDockKey(k) })
	}
	row := func() *el.DivEl { return el.Div().Row().Items(el.Center).Gap(2) }
	extra := row()
	switch {
	case s.showNumbers || s.showSymbols:
		chars := "1234567890"
		if s.showSymbols {
			chars = commonKeyboardSymbols + moreKeyboardSymbols
		}
		for _, ch := range chars {
			extra.Child(button(string(ch), string(ch), "", false, func() {
				if t := s.terminalView; t != nil {
					t.sendAuxiliaryKey(ch)
				} else {
					s.screen.resetTextInput()
					s.screen.typeText(string(ch))
				}
			}))
		}
	case s.showFn:

		for i := range 12 {
			extra.Child(keyButton(dockKey{fmt.Sprintf("F%d", i+1), fmt.Sprintf("F%d", i+1), uv.KeyF1 + rune(i), rfb.XKF1 + uint32(i), false}))
		}
	case s.showMore:
		for _, k := range dockNavigation {
			extra.Child(keyButton(k))
		}
		alternate := dockKey{"Super", "Cmd", 0, rfb.XKSuperL, true}
		if s.conn.Proto == connection.ProtocolMac {
			alternate = dockKey{"Alt", "Alt", 0, rfb.XKAltL, true}
		}
		extra.Child(keyButton(alternate))
		if s.terminalView == nil {
			extra.Child(button("Keep key bar open", "", "pin", s.screen.keyBarPinned, func() { s.setKeyBarPinned(!s.screen.keyBarPinned) }))
		}
		if s.terminalView != nil || (s.screen.clipboard && s.screen.richClipboard()) {
			extra.Child(button("Paste", "Paste", "", false, func() {
				if t := s.terminalView; t != nil {
					t.paste = true
					return
				}
				s.screen.resetTextInput()
				s.screen.releaseLatched()
				if input, ok := s.screen.input.(interface{ PasteLocal() }); ok {
					s.screen.dismissSelection()
					input.PasteLocal()
				} else {
					s.screen.shortcut(rfb.XKSuperL, 'v')
				}
			}))
		}
	}

	column := el.Div().Name("Keyboard extensions").NoShrink()
	expanded := s.keyBarHeight() > keyRowHeight
	if s.dockCategories && expanded {
		menu := sessionPanelSurface("Keyboard categories").P(6).Gap(4).W(el.Dp(180))
		for _, p := range []struct{ name, face, id string }{{"Numbers", "123", "numbers"}, {"Symbols", "#+=", "symbols"}, {"Function keys", "Fn", "fn"}, {"More keys", "Navigation", "more"}} {
			menu.Child(control().Focusable(false).Name(p.name).H(el.Dp(40)).Px(10).Rounded(6).OnClick(func() {
				s.toggleDockPage(p.id)
				s.dockCategories = false
			}).Child(el.Text(p.face).TextSize(13)))
		}
		cx.Overlay("dock-categories", el.Anchored("dock-category", menu).Placement(el.Top, el.Start).Offset(4).OnDismiss(func() { s.dockCategories = false }))
	}
	if s.keyboardDockHeight(cx) > keyRowHeight {
		title := "123"
		if s.showSymbols {
			title = "#+="
		}
		if s.showFn {
			title = "Fn"
		}
		if s.showMore {
			title = "Nav"
		}
		category := control().Focusable(false).ID("dock-category").Name("Keyboard category").W(el.Dp(42)).H(el.Dp(36)).Rounded(7).Bg(colChromeKey).Center().OnClick(func() { s.focusDock(); s.dockCategories = !s.dockCategories }).Child(el.Text(title + " ▾").TextSize(11).TextColor(colOnChrome))
		column.Child(el.Div().Name("Additional keyboard rows").H(el.Dp(keyRowHeight)).NoShrink().Child(
			el.Div().Name("Additional keys").Row().H(el.Dp(keyRowHeight)).Px(4).Gap(4).Items(el.Center).Bg(colChrome).Child(category, el.Div().W(el.Dp(0)).Grow().ScrollX().Child(extra))))
	}
	compact = true
	keys := row()
	for _, k := range dockCommon[:3] {
		keys.Child(keyButton(k))
	}
	keys.Child(keyButton(dockKey{"Shift", "Shift", 0, rfb.XKShiftL, true}))
	modifier := dockKey{"Alt", "Alt", 0, rfb.XKAltL, true}
	if s.conn.Proto == connection.ProtocolMac {
		modifier = dockKey{"⌘", "Cmd", 0, rfb.XKSuperL, true}
	}
	keys.Child(keyButton(modifier))
	keys.Child(button("Input source", "中/英", "", false, s.switchDockInput))
	for _, k := range dockCommon[3:] {
		keys.Child(keyButton(k))
	}
	main := sessionDockRow("Common keys", keys, button("Keyboard extensions toggle", "", "more", expanded, func() {
		if expanded {
			s.showNumbers, s.showSymbols, s.showFn, s.showMore = false, false, false, false
			s.dockCategories = false
		} else {
			s.toggleDockPage("numbers")
		}
	}))
	if !s.a.desktop {
		open := s.screen.keyboard
		if s.terminalView != nil {
			open = s.terminalView.keyboard
		}
		name, glyph := "Keyboard", "keyboard"
		if open {
			name, glyph = "Hide keyboard", "hidekbd"
		}
		main.Child(button(name, "", glyph, open, func() {
			if t := s.terminalView; t != nil {
				if open {
					t.hideKeyboard = true
				} else {
					t.showKeyboard = true
				}
			} else {
				s.screen.setKeyboard(!open)
			}
		}))
	}
	return column.Child(main)
}

func dockModifier(sym uint32) uv.KeyMod {
	switch sym {
	case rfb.XKControlL:
		return uv.ModCtrl
	case rfb.XKShiftL:
		return uv.ModShift
	case rfb.XKAltL:
		return uv.ModAlt
	case rfb.XKSuperL:
		return uv.ModSuper
	}
	return 0
}
func (t *terminalView) dockModifiers() uv.KeyMod {
	mods := t.auxiliaryMods
	if t.ctrl {
		mods |= uv.ModCtrl
	}
	return mods
}
func (s *sessionView) switchDockInput() {
	if s.terminalView == nil {
		s.screen.switchInput(s.conn.InputSwitchKey())
		return
	}
	if s.a.switchInputSource == nil {
		s.notice = "Use the system keyboard’s language key to switch input."
		return
	}
	s.a.switchInputSource(func(err error) {
		if err != nil {
			core.Update(func() { s.notice = err.Error() })
		}
	})
}
