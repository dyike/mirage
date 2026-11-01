package ui

import (
	"fmt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/ui/el"
)

func (s *sessionView) sshKeyBar(cx *el.Context) el.Element {
	t := s.terminalView
	button := func(id, label, face string, selected bool, fn func()) el.Element {
		return keyboardExtensionButton(cx, id, label, face, "", selected, func() { t.focusRequested = true; fn() })
	}
	keyButton := func(id, label, face string, code rune) el.Element {
		return button(id, label, face, false, func() { t.sendAuxiliaryKey(code) })
	}
	width, _ := cx.ViewportSize()
	if s.a.desktop {
		width -= s.a.lib.sessionSidebarExtent(cx, width)
	}
	keyboard := func() el.Element {
		label, ic := "Keyboard", "keyboard"
		if t.keyboard {
			label, ic = "Hide keyboard", "hidekbd"
		}
		return keyboardExtensionButton(cx, "ssh-keyboard", label, label, ic, t.keyboard, func() {
			if t.keyboard {
				t.hideKeyboard = true
			} else {
				t.showKeyboard = true
			}
		})
	}
	column := el.Div().NoShrink()
	if s.sshEnded != "" {
		return column
	}
	if t.moreKeys {
		extra := el.Div()
		options := el.Div().Row().Gap(4).Child(
			button("ssh-numbers", "Numbers", "123", s.showNumbers, func() { s.showNumbers = !s.showNumbers }),
			button("ssh-function-keys", "Function keys", "fn", s.showFn, func() { s.showFn, s.showSymbols = !s.showFn, false }),
			button("ssh-symbols", "Symbols", "#+=", s.showSymbols, func() { s.showSymbols, s.showFn = !s.showSymbols, false }),
			button("ssh-paste", "Paste", "Paste", false, func() { t.paste = true }),
		)
		if !s.a.desktop && width < 380 {
			options.Child(keyboard())
		}
		extra.Child(keyboardRow("SSH keyboard options", options))
		navigation := el.Div().Row().Gap(4)
		for _, k := range []struct {
			label, face string
			code        rune
		}{
			{"Home", "Home", uv.KeyHome}, {"End", "End", uv.KeyEnd},
			{"Page up", "PgUp", uv.KeyPgUp}, {"Page down", "PgDn", uv.KeyPgDown},
			{"Insert", "Ins", uv.KeyInsert}, {"Delete", "Del", uv.KeyDelete},
		} {
			navigation.Child(keyButton("ssh-key-"+k.label, k.label, k.face, k.code))
		}
		extra.Child(keyboardRow("SSH navigation keys", navigation))
		if s.showFn {
			keys := el.Div().Row().Gap(4)
			for i := range 12 {
				label := fmt.Sprintf("F%d", i+1)
				keys.Child(keyButton("ssh-"+label, label, label, uv.KeyF1+rune(i)))
			}
			extra.Child(keyboardRow("SSH function keys", keys))
		} else if s.showSymbols {
			keys := el.Div().Row().Gap(4)
			for _, ch := range moreKeyboardSymbols {
				keys.Child(keyButton(fmt.Sprintf("ssh-symbol-%x", ch), string(ch), string(ch), ch))
			}
			extra.Child(keyboardRow("SSH symbols", keys))
		}
		if s.showNumbers {
			keys := el.Div().Row().Gap(4)
			for _, ch := range "1234567890" + commonKeyboardSymbols {
				keys.Child(keyButton(fmt.Sprintf("ssh-number-%x", ch), string(ch), string(ch), ch))
			}
			extra.Child(keyboardRow("SSH numbers", keys))
		}
		column.Child(el.Div().Name("SSH additional keyboard rows").H(el.Dp(s.sshExtraKeysHeight(cx))).NoShrink().ScrollY().Child(extra))
	}
	row := el.Div().Name("SSH keyboard extensions").Row().Items(el.Center).NoShrink().H(el.Dp(keyRowHeight)).Px(4).Gap(2).Bg(colChrome)
	row.Child(keyButton("ssh-key-Escape", "Escape", "Esc", uv.KeyEscape), keyButton("ssh-key-Tab", "Tab", "Tab", uv.KeyTab), button("ssh-ctrl", "Control", "Ctrl", t.ctrl, func() { t.ctrl = !t.ctrl }))
	for _, k := range []struct {
		label, face string
		code        rune
	}{
		{"Left arrow", "←", uv.KeyLeft}, {"Down arrow", "↓", uv.KeyDown}, {"Up arrow", "↑", uv.KeyUp}, {"Right arrow", "→", uv.KeyRight},
	} {
		row.Child(keyButton("ssh-key-"+k.label, k.label, k.face, k.code))
	}
	row.Child(el.Div().Grow(), keyboardExtensionButton(cx, "ssh-more-keys", "More keys", "", "more", t.moreKeys, func() { t.moreKeys = !t.moreKeys; t.focusRequested = true }))
	if !s.a.desktop && width >= 380 {
		row.Child(keyboard())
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

func (s *sessionView) sshExtraKeysHeight(cx *el.Context) float32 {
	if s.terminalView == nil || !s.terminalView.moreKeys || s.sshEnded != "" {
		return 0
	}
	rows := 2
	if s.showFn || s.showSymbols {
		rows++
	}
	if s.showNumbers {
		rows++
	}
	_, height := cx.ViewportSize()
	return min(float32(rows*keyRowHeight), max(0, height-160))
}
