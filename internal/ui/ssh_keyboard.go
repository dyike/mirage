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

const selectionBarHeight = 40

func (s *sessionView) sshSelectionBar(cx *el.Context) el.Element {
	t := s.terminalView
	button := func(id, label, caption string, fn func()) el.Element {
		return el.Div().ID(id).Name(label).Focusable(false).H(el.Dp(selectionBarHeight)).Px(12).Center().CursorPointer().OnClick(fn).Child(el.Text(caption).TextSize(13).Medium())
	}
	divider := func() el.Element { return el.Div().W(el.Dp(1)).H(el.Dp(20)).Bg(colChromeHi) }
	bar := el.Div().Name("Terminal selection actions").NoShrink().
		Row().Items(el.Center).H(el.Dp(selectionBarHeight)).Rounded(20).TextColor(colOnChrome)
	// Keep Paste on the cursor side even when the menu opens to the left.
	right := t.menuAtCursor && t.frame.Cursor.X >= t.frame.Columns/2
	paste := button("ssh-paste-selection", "Paste", "Paste", func() {
		t.paste = true
		t.selected = false
		t.selecting = false
		t.touchPending = false
		t.touchHandle = 0
	})
	cancel := button("ssh-cancel-selection", "Cancel selection", "×", func() {
		t.selected = false
		t.selecting = false
		t.touchPending = false
		t.touchHandle = 0
	})
	if right {
		bar.Child(cancel, divider())
	} else if t.menuAtCursor {
		bar.Child(paste, divider())
	}
	if !t.pasteOnly {
		bar.Child(button("ssh-copy-selection", "Copy", "Copy", func() { t.copySelected = true }), divider())
	}
	if !t.menuAtCursor {
		bar.Child(paste, divider())
	}
	bar.Child(button("ssh-select-all", "Select all", "Select all", t.selectAll), divider())
	if right {
		bar.Child(paste)
	} else {
		bar.Child(cancel)
	}
	if nativeGlassActive() {
		darkGlass(bar)
	} else {
		bar.Rounded(10).Bg(colChrome).Border(1, colChromeHi).Shadow(theme.ElevationMd)
	}
	// Both the menu and the cells are relative to the padded terminal grid.
	start, end := t.selectionHandlePositions(t.cellW, t.cellH)
	handle := start
	if t.menuAtCursor {
		handle.X = t.frame.Cursor.X*t.cellW + t.cellW/2
		handle.Y = (t.frame.Cursor.Y + 1) * t.cellH
	} else if t.menuAtEnd {
		handle = end
	} else if start.Y == end.Y && t.anchor != t.caret {
		handle.X = (start.X + end.X) / 2
	}
	scale := cx.PixelScale()
	bottom := float32(handle.Y) / scale
	top := bottom - float32(t.cellH)/scale
	const gap = 8
	y := top - selectionBarHeight - gap
	shift := s.terminalKeyBarShift(cx)
	if y < shift {
		y = bottom + gap
	}
	visibleHeight := float32(min(t.rows, t.frame.Rows)*t.cellH) / scale
	y = max(shift, min(y, visibleHeight-selectionBarHeight))
	if s.keyBarVisible() && s.overlayKeys() {
		at, _, _, _ := s.keyBarBounds(cx)
		dockTop := at.Y - s.a.safeTop - 10 + shift
		if y+selectionBarHeight > dockTop && y < dockTop+s.keyboardDockHeight(cx) {
			y = max(shift, dockTop-gap-selectionBarHeight)
		}
	}
	// Let the spacer shrink at the right edge using the bar's measured width.
	offset := float32(24)
	if t.menuAtCursor {
		// Align the Paste button itself with the cursor, clamping at the edges.
		pasteWidth, _ := cx.LastSize("ssh-paste-selection")
		if pasteWidth == 0 {
			pasteWidth = 58
		}
		offset = pasteWidth / 2
	}
	row := el.Div().Absolute().Left(0).Right(0).Top(y).Row()
	x := float32(handle.X) / scale
	if right {
		width := float32(t.frame.Columns*t.cellW) / scale
		return row.Justify(el.End).Child(bar, el.Div().W(el.Dp(max(0, width-x-offset))))
	}
	return row.Child(el.Div().W(el.Dp(max(0, x-offset))), bar)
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
