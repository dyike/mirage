package ui

import (
	"fmt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/ui/el"
)

func (s *sessionView) sshKeyBar(cx *el.Context) el.Element {
	t := s.terminalView
	button := func(id, label, face string, selected bool, fn func()) el.Element {
		bg, fg, _ := choiceColors(selected, true)
		return control().ID(id).Name(label).Focusable(false).Selected(selected).NoShrink().MinW(el.Dp(40)).H(el.Dp(36)).Px(8).Rounded(7).Bg(bg).TextColor(fg).Center().CursorPointer().OnClick(func() { t.focusRequested = true; fn() }).Child(el.Text(face).TextSize(14).Medium())
	}
	keyButton := func(id, label, face string, code rune) el.Element {
		return button(id, label, face, false, func() { t.sendAuxiliaryKey(code) })
	}
	column := el.Div().NoShrink()
	extra := el.Div()
	if s.sshEnded == "" {
		if s.showFn {
			functionKeys := el.Div().Row().Gap(4)
			for i := range 12 {
				label := fmt.Sprintf("F%d", i+1)
				functionKeys.Child(keyButton("ssh-"+label, label, label, uv.KeyF1+rune(i)))
			}
			extra.Child(keyboardRow("SSH function keys", functionKeys))
		} else if s.showSymbols {
			symbols := el.Div().Row().Gap(4)
			for _, ch := range moreKeyboardSymbols {
				symbols.Child(keyButton(fmt.Sprintf("ssh-symbol-%x", ch), string(ch), string(ch), ch))
			}
			extra.Child(keyboardRow("SSH symbols", symbols))
		}
		if s.showNumbers {
			numbers := el.Div().Row().Gap(4)
			for _, ch := range "1234567890" + commonKeyboardSymbols {
				numbers.Child(keyButton(fmt.Sprintf("ssh-number-%x", ch), string(ch), string(ch), ch))
			}
			extra.Child(keyboardRow("SSH numbers", numbers))
		}
		if height := s.keyboardDockHeight(cx) - keyRowHeight; height > 0 {
			column.Child(el.Div().Name("SSH additional keyboard rows").H(el.Dp(height)).NoShrink().ScrollY().Child(extra))
		}
	}
	keys := el.Div().Row().Gap(4)
	if s.sshEnded == "" {
		keys.Child(
			button("ssh-numbers", "Numbers", "123", s.showNumbers, func() { s.showNumbers = !s.showNumbers }),
			button("ssh-function-keys", "Function keys", "fn", s.showFn, func() { s.showFn, s.showSymbols = !s.showFn, false }),
			button("ssh-symbols", "Symbols", "#+=", s.showSymbols, func() { s.showSymbols, s.showFn = !s.showSymbols, false }),
		)
		keys.Child(button("ssh-ctrl", "Control", "Ctrl", t.ctrl, func() { t.ctrl = !t.ctrl }))
		for _, k := range []struct {
			label, face string
			code        rune
		}{
			{"Escape", "Esc", uv.KeyEscape}, {"Tab", "Tab", uv.KeyTab},
			{"Home", "Home", uv.KeyHome}, {"End", "End", uv.KeyEnd},
			{"Page up", "PgUp", uv.KeyPgUp}, {"Page down", "PgDn", uv.KeyPgDown},
			{"Insert", "Ins", uv.KeyInsert}, {"Delete", "Del", uv.KeyDelete},
		} {
			keys.Child(keyButton("ssh-key-"+k.label, k.label, k.face, k.code))
		}
	}
	row := el.Div().Name("SSH keyboard extensions").Row().Items(el.Center).NoShrink().H(el.Dp(keyRowHeight)).Px(8).Gap(4).Bg(colChrome)
	row.Child(el.Div().W(el.Dp(0)).Grow().ScrollX().Child(keys))
	if s.sshEnded == "" {
		for _, k := range []struct {
			label, face string
			code        rune
		}{
			{"Left arrow", "←", uv.KeyLeft}, {"Down arrow", "↓", uv.KeyDown}, {"Up arrow", "↑", uv.KeyUp}, {"Right arrow", "→", uv.KeyRight},
		} {
			row.Child(keyButton("ssh-key-"+k.label, k.label, k.face, k.code))
		}
		row.Child(control().ID("ssh-paste").Name("Paste").Focusable(false).Size(el.Dp(40)).NoShrink().Rounded(7).Center().CursorPointer().OnClick(func() { t.paste = true }).Child(icon(cx, "paste", 20, colOnChrome)))
		if !s.a.desktop {
			label, ic := "Keyboard", "keyboard"
			if t.keyboard {
				label, ic = "Hide keyboard", "hidekbd"
			}
			row.Child(control().ID("ssh-keyboard").Name(label).Focusable(false).Selected(t.keyboard).Size(el.Dp(40)).NoShrink().Center().CursorPointer().OnClick(func() {
				if t.keyboard {
					t.hideKeyboard = true
				} else {
					t.showKeyboard = true
				}
			}).Child(icon(cx, ic, 20, colOnChrome)))
		}
	}
	return column.Child(row)
}

func (t *terminalView) sendAuxiliaryKey(code rune) {
	if t.session.sshEnded != "" {
		return
	}
	t.flushIME()
	if len(t.ime.text) != 0 || t.ime.composing {
		return
	}
	ev := uv.KeyPressEvent{Code: code}
	if t.ctrl {
		ev.Mod = uv.ModCtrl
	} else if code >= 32 && code < 127 {
		ev.Text = string(code)
	}
	ok := t.terminal.Key(ev)
	if ok {
		t.ctrl = false
		t.scroll = 0
		t.selected = false
	}
	t.send(ok)
}
