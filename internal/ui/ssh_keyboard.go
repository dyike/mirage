package ui

import (
	"fmt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
)

func (s *sessionView) sshKeyBar(cx *el.Context) el.Element {
	t := s.terminalView
	button := func(id, label, face string, selected bool, fn func()) el.Element {
		return keyboardExtensionButton(cx, id, label, face, "", selected, func() { t.focusRequested = true; fn() })
	}
	keyButton := func(id, label, face string, code rune) el.Element {
		return button(id, label, face, false, func() { t.sendAuxiliaryKey(code) })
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
	if s.sshEnded != "" {
		return el.Div().NoShrink()
	}
	keys := el.Div().Row().Items(el.Center).Gap(2)
	addCharacters := func(chars string) {
		for _, ch := range chars {
			keys.Child(keyButton(fmt.Sprintf("ssh-char-%x", ch), string(ch), string(ch), ch))
		}
	}
	switch {
	case s.showNumbers:
		addCharacters("1234567890")
	case s.showSymbols:
		addCharacters(commonKeyboardSymbols + moreKeyboardSymbols)
	case t.moreKeys:
		keys.Child(button("ssh-function-keys", "Function keys", "fn", s.showFn, func() { s.showFn = !s.showFn }))
		if s.showFn {
			for i := range 12 {
				label := fmt.Sprintf("F%d", i+1)
				keys.Child(keyButton("ssh-"+label, label, label, uv.KeyF1+rune(i)))
			}
		} else {
			for _, k := range []struct {
				label, face string
				code        rune
			}{
				{"Home", "Home", uv.KeyHome}, {"End", "End", uv.KeyEnd},
				{"Page up", "PgUp", uv.KeyPgUp}, {"Page down", "PgDn", uv.KeyPgDown},
				{"Insert", "Ins", uv.KeyInsert}, {"Delete", "Del", uv.KeyDelete},
			} {
				keys.Child(keyButton("ssh-key-"+k.label, k.label, k.face, k.code))
			}
			keys.Child(button("ssh-paste", "Paste", "Paste", false, func() { t.paste = true }))
		}
	}
	extra := keys
	keys = el.Div().Row().Items(el.Center).Gap(2)
	keys.Child(keyButton("ssh-key-Escape", "Escape", "Esc", uv.KeyEscape), keyButton("ssh-key-Tab", "Tab", "Tab", uv.KeyTab), button("ssh-ctrl", "Control", "Ctrl", t.ctrl, func() { t.ctrl = !t.ctrl }))
	for _, k := range []struct {
		label, face string
		code        rune
	}{
		{"Left arrow", "←", uv.KeyLeft}, {"Down arrow", "↓", uv.KeyDown}, {"Up arrow", "↑", uv.KeyUp}, {"Right arrow", "→", uv.KeyRight},
	} {
		keys.Child(keyButton("ssh-key-"+k.label, k.label, k.face, k.code))
	}
	// Keep common controls below the single optional extension row.
	row := el.Div().Name("SSH keyboard extensions").Row().Items(el.Center).NoShrink().H(el.Dp(keyRowHeight)).Px(4).Gap(2).Bg(colChrome)
	row.Child(el.Div().Grow().ScrollX().Child(keys),
		button("ssh-numbers", "Numbers", "123", s.showNumbers, func() { s.showNumbers = !s.showNumbers; s.showSymbols, t.moreKeys, s.showFn = false, false, false }),
		button("ssh-symbols", "Symbols", "#+=", s.showSymbols, func() { s.showSymbols = !s.showSymbols; s.showNumbers, t.moreKeys, s.showFn = false, false, false }),
		keyboardExtensionButton(cx, "ssh-more-keys", "More keys", "", "more", t.moreKeys, func() {
			t.moreKeys = !t.moreKeys
			s.showNumbers, s.showSymbols, s.showFn = false, false, false
			t.focusRequested = true
		}),
	)
	if !s.a.desktop {
		row.Child(keyboard())
	}
	if s.showNumbers || s.showSymbols || t.moreKeys {
		return el.Div().NoShrink().Child(keyboardRow("SSH additional keys", extra), row)
	}
	return row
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

func (s *sessionView) sshSelectionBar(cx *el.Context) el.Element {
	t := s.terminalView
	button := func(id, label, caption string, fn func()) el.Element {
		return el.Div().ID(id).Name(label).Focusable(false).H(el.Dp(40)).Px(12).Center().CursorPointer().OnClick(fn).Child(el.Text(caption).TextSize(13).Medium())
	}
	divider := func() el.Element { return el.Div().W(el.Dp(1)).H(el.Dp(20)).Bg(colChromeHi) }
	return el.Div().Name("Terminal selection actions").Absolute().Left(t.selectionMenu.X+8).Top(t.selectionMenu.Y+8).
		Row().Items(el.Center).H(el.Dp(40)).Rounded(10).Bg(colChrome).TextColor(colOnChrome).Border(1, colChromeHi).Shadow(theme.ElevationMd).Child(
		button("ssh-copy-selection", "Copy", "Copy", func() { t.copySelected = true }), divider(),
		button("ssh-select-all", "Select all", "Select all", func() { t.anchor = 0; t.caret = len(t.frame.Cells) - 1; t.selected = true }), divider(),
		button("ssh-cancel-selection", "Cancel selection", "×", func() { t.selected = false; t.selecting = false; t.touchPending = false; t.touchHandle = 0 }),
	)
}
