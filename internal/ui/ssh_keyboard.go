package ui

import (
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"strings"
	"time"
	"unicode"
)

func (t *terminalView) toggleDockModifier(mod uv.KeyMod) {
	if mod == 0 {
		return
	}
	if t.modLastTap == nil {
		t.modLastTap = map[uv.KeyMod]time.Time{}
	}
	now := time.Now()
	if t.lockedMods&mod != 0 {
		t.lockedMods &^= mod
		if mod == uv.ModCtrl {
			t.ctrl = false
		} else {
			t.auxiliaryMods &^= mod
		}
		delete(t.modLastTap, mod)
		return
	}
	latched := t.dockModifiers()&mod != 0
	if latched {
		if prev := t.modLastTap[mod]; !prev.IsZero() && now.Sub(prev) <= modifierDoubleTapWindow {
			t.lockedMods |= mod
			return
		}
		if mod == uv.ModCtrl {
			t.ctrl = false
		} else {
			t.auxiliaryMods &^= mod
		}
		delete(t.modLastTap, mod)
		return
	}
	if mod == uv.ModCtrl {
		t.ctrl = true
	} else {
		t.auxiliaryMods |= mod
	}
	t.modLastTap[mod] = now
}

func (t *terminalView) dockModifierLocked(mod uv.KeyMod) bool {
	return mod != 0 && t.lockedMods&mod != 0
}

func (t *terminalView) clearTransientDockModifiers() {
	t.ctrl = t.lockedMods&uv.ModCtrl != 0
	t.auxiliaryMods = t.lockedMods &^ uv.ModCtrl
}

func (t *terminalView) resetDockModifiers() {
	t.ctrl, t.auxiliaryMods, t.lockedMods = false, 0, 0
	clear(t.modLastTap)
}

func (t *terminalView) sendAuxiliaryKey(code rune) {
	if t.session.sshEnded != "" {
		return
	}
	t.flushIME()
	if len(t.ime.text) != 0 || t.ime.composing {
		return
	}
	ev := terminalDockEvent(code, t.dockModifiers())
	ok := t.terminal.Key(ev)
	if ok {
		t.clearTransientDockModifiers()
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
	bar := el.Div().Name("Terminal selection actions").Absolute().Left(t.selectionMenu.X+8).Top(t.selectionMenu.Y+8).
		Row().Items(el.Center).H(el.Dp(40)).Rounded(20).TextColor(colOnChrome).Child(
		button("ssh-copy-selection", "Copy", "Copy", func() { t.copySelected = true }), divider(),
		button("ssh-paste-selection", "Paste", "Paste", func() {
			t.paste = true
			t.selected = false
			t.selecting = false
			t.touchPending = false
			t.touchHandle = 0
		}), divider(),
		button("ssh-select-all", "Select all", "Select all", func() { t.anchor = 0; t.caret = len(t.frame.Cells) - 1; t.selected = true }), divider(),
		button("ssh-cancel-selection", "Cancel selection", "×", func() { t.selected = false; t.selecting = false; t.touchPending = false; t.touchHandle = 0 }),
	)
	if nativeGlassActive() {
		darkGlass(bar)
	} else {
		bar.Rounded(10).Bg(colChrome).Border(1, colChromeHi).Shadow(theme.ElevationMd)
	}
	return bar
}

// Apply latched modifiers to both software text and auxiliary keys.
func terminalDockEvent(code rune, mods uv.KeyMod) uv.KeyPressEvent {
	if mods&uv.ModShift != 0 && code >= 32 && code < 127 {
		code = unicode.ToUpper(code)
		plain := "`1234567890-=[]\\;',./"
		shifted := `~!@#$%^&*()_+{}|:"<>?`
		if i := strings.IndexRune(plain, code); i >= 0 {
			code = []rune(shifted)[i]
		}
	}
	if mods&uv.ModCtrl != 0 {
		code = unicode.ToLower(code)
	}
	ev := uv.KeyPressEvent{Code: code, Mod: mods}
	if mods == 0 && code >= 32 && code < 127 {
		ev.Text = string(code)
	}
	return ev
}
