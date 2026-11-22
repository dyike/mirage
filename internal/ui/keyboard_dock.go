package ui

import (
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
	"github.com/dyike/mirage/internal/systemclipboard"
	"image/color"
	"slices"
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
	s.showExtra = true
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
	prefs := s.a.store.PreferencesSnapshot()
	renderRow := func(layer string) el.Element {
		layout := keyboardLayer(prefs, layer)
		// Keep collapse reachable even when a custom layout omits or moves it.
		if layer == "main" {
			layout = slices.DeleteFunc(layout, func(id string) bool { return id == "collapse" })
			at := len(layout)
			if at > 0 && layout[at-1] == "keyboard" {
				at--
			}
			layout = slices.Insert(layout, at, "collapse")
		}
		keyWidth := float32(36)
		if layer == "main" && !prefs.KeyboardCustom {
			keyWidth = min(float32(36), max(float32(24), (width-32)/float32(len(defaultKeyboardKeys))))
		}
		if layer == "numbers" && len(layout) == 10 {
			digits := true
			for _, id := range layout {
				item, _ := keyboardItemByID(id)
				digits = digits && item.character >= '0' && item.character <= '9'
			}
			if digits {
				keyWidth = min(float32(36), max(float32(24), (width-26)/10))
			}
		}
		button := func(name, face, glyph string, on bool, fn func()) el.Element {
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
			return control().ID("dock-" + layer + "-" + name).Name(name).W(el.Dp(keyWidth)).H(el.Dp(36)).NoShrink().Rounded(6).Bg(bg).TextColor(fg).Center().Selected(on).OnClick(func() { s.focusDock(); fn() }).Child(content)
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
					k.name, k.face, glyph = "Option", "Alt", "key-option"
				case rfb.XKSuperL:
					k.name, k.face = "⌘", "Cmd"
				case rfb.XKControlL:
					glyph = "key-control"
				}
			}
			return button(k.name, k.face, glyph, s.dockLatched(k), func() { s.sendDockKey(k) })
		}
		keys := el.Div().Row().Items(el.Center).Gap(2)
		split := len(layout)
		if layer == "main" {
			for split > 0 && (layout[split-1] == "extensions" || layout[split-1] == "keyboard" || layout[split-1] == "collapse") {
				split--
			}
		}
		var trailing []el.Element
		for index, id := range layout {
			item, _ := keyboardItemByID(id)
			var rendered el.Element
			switch {
			case item.character != 0:
				face := item.label
				if item.character == ' ' {
					face = "Space"
				}
				rendered = button(item.label, face, "", false, func() {
					if t := s.terminalView; t != nil {
						t.sendAuxiliaryKey(item.character)
					} else {
						s.screen.resetTextInput()
						s.screen.typeText(string(item.character))
					}
				})
			case item.action == "primary":
				modifier := dockKey{"Alt", "Alt", 0, rfb.XKAltL, true}
				if s.conn.Proto == connection.ProtocolMac {
					modifier = dockKey{"⌘", "Cmd", 0, rfb.XKSuperL, true}
				}
				rendered = keyButton(modifier)
			case item.action == "input":
				rendered = button("Input source", "中/英", "", false, s.switchDockInput)
			case item.action == "paste":
				rendered = button("Paste", "Paste", "", false, s.pasteDock)
			case item.action == "pin":
				if s.terminalView == nil {
					rendered = button("Keep key bar open", "", "pin", s.screen.keyBarPinned, func() { s.setKeyBarPinned(!s.screen.keyBarPinned) })
				}
			case item.action == "extensions":
				rendered = button("Keyboard extensions toggle", "", "more", s.showExtra, func() {
					s.showExtra = !s.showExtra
					if !s.showExtra {
						s.showNumbers, s.showSymbols, s.showFn, s.showMore = false, false, false, false
					}
				})
			case item.action == "collapse":
				rendered = button("Collapse key bar", "", "hide-toolbar-bottom", false, s.collapseKeyboardDock)
			case item.action == "keyboard":
				if !s.a.desktop {
					open := s.screen.keyboard
					if s.terminalView != nil {
						open = s.terminalView.keyboard
					}
					name, glyph := "Keyboard", "keyboard"
					if open {
						name, glyph = "Hide keyboard", "hidekbd"
					}
					rendered = button(name, "", glyph, open, func() {
						if t := s.terminalView; t != nil {
							if open {
								t.hideKeyboard = true
							} else {
								t.showKeyboard = true
							}
						} else {
							s.screen.setKeyboard(!open)
						}
					})
				}
			case item.action != "":
				name := map[string]string{"numbers": "Numbers", "symbols": "Symbols", "fn": "Function keys", "more": "More keys"}[item.action]
				on := map[string]bool{"numbers": s.showNumbers, "symbols": s.showSymbols, "fn": s.showFn, "more": s.showMore}[item.action]
				face := item.label
				if item.action == "more" {
					face = "Nav"
				}
				rendered = button(name, face, "", on, func() { s.toggleDockPage(item.action) })
			default:
				rendered = keyButton(item.key)
			}
			if rendered != nil {
				if layer == "main" && id == "keyboard" && s.hasMobileMicrophone() {
					mic := s.mobileMicrophoneButton(cx)
					if index >= split {
						trailing = append(trailing, mic)
					} else {
						keys.Child(mic)
					}
				}
				if index >= split {
					trailing = append(trailing, rendered)
				} else {
					keys.Child(rendered)
				}
			}
		}
		if layer == "main" && !slices.Contains(layout, "keyboard") && s.hasMobileMicrophone() {
			trailing = append(trailing, s.mobileMicrophoneButton(cx))
		}
		if layer == "extra" && s.terminalView == nil && s.screen.manualClipboard {
			keys.Child(control().ID("copy-to-phone").Name("Copy to phone").W(el.Dp(96)).H(el.Dp(36)).NoShrink().Rounded(6).Bg(colChromeKey).Center().OnClick(s.copyRemoteToPhone).Child(el.Text("Copy to phone").TextSize(11)))
		}
		name := "Common keys"
		if layer != "main" {
			name = "Keyboard layer " + layer
		}
		row := sessionDockRow(name, keys, trailing...)
		if layer == "main" && s.restingKeyboardRow() {
			row.Bg(color.NRGBA{})
		}
		return row
	}
	column := el.Div().Name("Keyboard extensions").NoShrink()
	if extraHeight := s.keyboardDockHeight(cx) - keyRowHeight; extraHeight > 0 {
		extra := el.Div()
		active := ""
		switch {
		case s.showNumbers:
			active = "numbers"
		case s.showSymbols:
			active = "symbols"
		case s.showFn:
			active = "fn"
		case s.showMore:
			active = "more"
		}
		if active != "" {
			extra.Child(renderRow(active))
		}
		if s.showExtra {
			extra.Child(renderRow("extra"))
		}
		column.Child(el.Div().Name("Additional keyboard rows").H(el.Dp(extraHeight)).NoShrink().ScrollY().Child(extra))
	}
	return column.Child(renderRow("main"))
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

func (s *sessionView) pasteDock() {
	if t := s.terminalView; t != nil {
		t.paste = true
		return
	}
	if !s.screen.clipboard || !s.screen.richClipboard() {
		s.notice = "Enable clipboard sharing to paste."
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
}

func (s *sessionView) copyRemoteToPhone() {
	if !s.screen.clipboard || s.screen.remoteClip == nil {
		s.notice = "Copy something on the remote desktop first."
		return
	}
	content := s.screen.remoteClip.Clone()
	go func() {
		err := systemclipboard.Write(content)
		core.Update(func() {
			if err != nil {
				s.notice = "Couldn't copy to phone: " + err.Error()
			}
		})
	}()
}
