package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"github.com/dyike/mirage/pkg/systemclipboard"
)

const (
	dockKeyWidth       = 44
	dockTouchSize      = 44
	dockRepeatDelay    = 360 * time.Millisecond
	dockRepeatInterval = 65 * time.Millisecond
)

// One layout and expansion state for SSH and remote desktops. Only input
// delivery and the platform keyboard boundary are protocol-specific.
type dockKey struct {
	name, face string
	terminal   rune
	remote     uint32
	modifier   bool
}

type dockShortcut struct {
	id, name, face string
	termRune       rune
	termMods       uv.KeyMod
	remoteKeys     []uint32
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

var sshShortcuts = []dockShortcut{
	{id: "ctrl-c", name: "Ctrl+C", face: "^C", termRune: 'c', termMods: uv.ModCtrl},
	{id: "ctrl-d", name: "Ctrl+D", face: "^D", termRune: 'd', termMods: uv.ModCtrl},
	{id: "ctrl-z", name: "Ctrl+Z", face: "^Z", termRune: 'z', termMods: uv.ModCtrl},
	{id: "ctrl-l", name: "Ctrl+L", face: "^L", termRune: 'l', termMods: uv.ModCtrl},
	{id: "ctrl-r", name: "Ctrl+R", face: "^R", termRune: 'r', termMods: uv.ModCtrl},
	{id: "ctrl-a", name: "Ctrl+A", face: "^A", termRune: 'a', termMods: uv.ModCtrl},
	{id: "ctrl-e", name: "Ctrl+E", face: "^E", termRune: 'e', termMods: uv.ModCtrl},
	{id: "ctrl-w", name: "Ctrl+W", face: "^W", termRune: 'w', termMods: uv.ModCtrl},
	{id: "ctrl-u", name: "Ctrl+U", face: "^U", termRune: 'u', termMods: uv.ModCtrl},
}

var macShortcuts = []dockShortcut{
	{id: "cmd-c", name: "⌘C", face: "⌘C", remoteKeys: []uint32{rfb.XKSuperL, 'c'}},
	{id: "cmd-v", name: "⌘V", face: "⌘V", remoteKeys: []uint32{rfb.XKSuperL, 'v'}},
	{id: "cmd-x", name: "⌘X", face: "⌘X", remoteKeys: []uint32{rfb.XKSuperL, 'x'}},
	{id: "cmd-z", name: "⌘Z", face: "⌘Z", remoteKeys: []uint32{rfb.XKSuperL, 'z'}},
	{id: "cmd-a", name: "⌘A", face: "⌘A", remoteKeys: []uint32{rfb.XKSuperL, 'a'}},
	{id: "cmd-space", name: "⌘Space", face: "⌘Space", remoteKeys: []uint32{rfb.XKSuperL, ' '}},
	{id: "cmd-tab", name: "⌘Tab", face: "⌘Tab", remoteKeys: []uint32{rfb.XKSuperL, rfb.XKTab}},
	{id: "cmd-w", name: "⌘W", face: "⌘W", remoteKeys: []uint32{rfb.XKSuperL, 'w'}},
}

var pcShortcuts = []dockShortcut{
	{id: "ctrl-c", name: "Ctrl+C", face: "Ctrl+C", remoteKeys: []uint32{rfb.XKControlL, 'c'}},
	{id: "ctrl-v", name: "Ctrl+V", face: "Ctrl+V", remoteKeys: []uint32{rfb.XKControlL, 'v'}},
	{id: "ctrl-x", name: "Ctrl+X", face: "Ctrl+X", remoteKeys: []uint32{rfb.XKControlL, 'x'}},
	{id: "ctrl-z", name: "Ctrl+Z", face: "Ctrl+Z", remoteKeys: []uint32{rfb.XKControlL, 'z'}},
	{id: "ctrl-a", name: "Ctrl+A", face: "Ctrl+A", remoteKeys: []uint32{rfb.XKControlL, 'a'}},
	{id: "alt-tab", name: "Alt+Tab", face: "Alt+Tab", remoteKeys: []uint32{rfb.XKAltL, rfb.XKTab}},
	{id: "win", name: "Win", face: "Win", remoteKeys: []uint32{rfb.XKSuperL}},
	{id: "ctrl-alt-del", name: "Ctrl+Alt+Del", face: "Ctrl+Alt+Del", remoteKeys: []uint32{rfb.XKControlL, rfb.XKAltL, rfb.XKDelete}},
}

func dockKeyRepeatable(k dockKey) bool {
	if k.modifier {
		return false
	}
	switch k.remote {
	case rfb.XKLeft, rfb.XKRight, rfb.XKUp, rfb.XKDown,
		rfb.XKBackSpace, rfb.XKDelete, rfb.XKPageUp, rfb.XKPageDown, rfb.XKTab:
		return true
	}
	return false
}

func (s *sessionView) dockPressTag(id string) *byte {
	if s.dockPressTags == nil {
		s.dockPressTags = map[string]*byte{}
	}
	tag := s.dockPressTags[id]
	if tag == nil {
		tag = new(byte)
		s.dockPressTags[id] = tag
	}
	return tag
}

func (s *sessionView) triggerDockHaptic() {
	if s.screen != nil && s.screen.haptic != nil {
		s.screen.haptic()
	}
}

func (s *sessionView) cancelDockPress() {
	s.dockPressedID = ""
	s.dockRepeatedID = ""
	s.dockRepeatAt = time.Time{}
}

func (s *sessionView) observeDockPress(gtx core.C, id string, repeatable bool, onRepeat func()) {
	tag := s.dockPressTag(id)
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, tag)
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: tag,
			Kinds:  pointer.Press | pointer.Drag | pointer.Move | pointer.Release | pointer.Cancel,
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			s.cancelDockPress()
			s.dockIdle = false
			s.dockPressedID = id
			s.dockPressPos = pe.Position
			s.triggerDockHaptic()
			if repeatable && onRepeat != nil {
				s.dockRepeatAt = gtx.Now.Add(dockRepeatDelay)
			}
		case pointer.Drag, pointer.Move:
			if s.dockPressedID == id {
				dx := float64(pe.Position.X - s.dockPressPos.X)
				dy := float64(pe.Position.Y - s.dockPressPos.Y)
				if math.Hypot(dx, dy) > float64(gtx.Dp(10)) {
					s.cancelDockPress()
				}
			}
		case pointer.Release, pointer.Cancel:
			if pe.Kind == pointer.Cancel && s.dockRepeatedID == id {
				s.dockRepeatedID = ""
			}
			if s.dockPressedID == id {
				s.dockPressedID = ""
				s.dockRepeatAt = time.Time{}
			}
		}
	}
	// Only the active key's draw pass may repeat, after processing its release.
	if !gtx.Enabled() || s.dockPressedID != id || s.dockRepeatAt.IsZero() {
		return
	}
	if !gtx.Now.Before(s.dockRepeatAt) {
		s.dockRepeatedID = id
		s.focusDock()
		onRepeat()
		s.dockRepeatAt = gtx.Now.Add(dockRepeatInterval)
	}
	gtx.Execute(op.InvalidateCmd{At: s.dockRepeatAt})
}

func (s *sessionView) focusDock() {
	if s.terminalView != nil {
		s.terminalView.focusRequested = true
	} else {
		s.screen.focusKeyboard()
	}
}

func (s *sessionView) toggleDockPage(page string) {
	on := map[string]bool{
		"shortcuts": s.showShortcuts,
		"numbers":   s.showNumbers,
		"symbols":   s.showSymbols,
		"fn":        s.showFn,
		"more":      s.showMore,
	}[page]
	s.showShortcuts, s.showNumbers, s.showSymbols, s.showFn, s.showMore = false, false, false, false, false
	if !on {
		switch page {
		case "shortcuts":
			s.showShortcuts = true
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
	s.syncSSHKeyboard()
	s.focusDock()
}

func (s *sessionView) sendDockKey(k dockKey) {
	s.focusDock()
	if t := s.terminalView; t != nil {
		if k.modifier {
			t.toggleDockModifier(dockModifier(k.remote))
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

func (s *sessionView) sendDockShortcut(sc dockShortcut) {
	s.focusDock()
	if t := s.terminalView; t != nil {
		if s.sshEnded != "" {
			return
		}
		t.flushIME()
		if len(t.ime.text) != 0 || t.ime.composing {
			return
		}
		ev := terminalDockEvent(sc.termRune, sc.termMods|t.dockModifiers())
		ok := t.terminal.Key(ev)
		if ok {
			t.clearTransientDockModifiers()
			t.scroll = 0
			t.selected = false
		}
		t.send(ok)
		return
	}
	s.screen.resetTextInput()
	s.screen.dismissSelection()
	s.screen.chord(sc.remoteKeys...)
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

func (s *sessionView) dockLocked(k dockKey) bool {
	if !k.modifier {
		return false
	}
	if s.terminalView != nil {
		return s.terminalView.dockModifierLocked(dockModifier(k.remote))
	}
	return s.screen.locked(k.remote)
}

// Match the UIKit keyboard appearance selected for this session in appWindow.Layout.
func dockPalette(ssh bool, prefs store.Preferences) uiPalette {
	if ssh && prefs.TerminalTheme == "light" {
		return lightPalette
	}
	return darkPalette
}

func (s *sessionView) keyboardRowInteractive(cx *el.Context, prefs store.Preferences, layer string, width, height float32, preview bool, layout []string, onSelectItem func(string)) el.Element {
	palette := dockPalette(isSSHSession(s), prefs)
	metricWidth := width
	overlay := !preview && s.overlayKeys()
	if overlay {
		palette.editor.A = 0
		palette.field.A = 232
		palette.muted = palette.ink
	}
	if !preview && !s.a.desktop {
		metricWidth, _ = cx.ViewportSize()
	}
	buttonSize, rowHeight := s.dockMetrics(metricWidth)
	keyWidth, chromeWidth, keyGap, sideInset := float32(dockKeyWidth), float32(38), float32(2), float32(8)
	if metricWidth < 600 {
		// Termius / Prompt 3 ergonomics: 38dp main keys + compact 34dp trailing
		// utility buttons so Esc, Tab, Ctrl and arrow keys are immediately reachable.
		keyWidth, chromeWidth, keyGap, sideInset = 38, 34, 2, 6
	} else if height > 0 && height < 420 {
		// Landscape phones are wider than 600 dp but still phone-sized.
		keyWidth, chromeWidth, keyGap, sideInset = 38, 34, 2, 8
	}

	var currentItemID string
	var currentKind string // "", "page", "chrome"

	renderKey := func(layer, name, face, glyph string, w float32, on, locked, repeatable bool, fn func()) el.Element {
		id := "dock-" + layer + "-" + name
		// Keep the press target stable when the keyboard toggle changes its label.
		if name == "Hide keyboard" {
			id = "dock-" + layer + "-Keyboard"
		}
		itemID := currentItemID
		kind := currentKind
		pressed := s.dockPressedID == id
		bg, fg := color.NRGBA{}, palette.ink
		radius := float32(8)
		h := buttonSize
		if kind == "chrome" || kind == "page" {
			fg = palette.muted
		}
		if kind == "page" {
			h -= 6
		}
		if pressed && !on {
			bg = palette.field
		}
		if on && kind == "chrome" {
			bg, fg = palette.field, palette.ink
		} else if on {
			bg, fg = palette.accent, colWhite
		}
		textSize := float32(13.5)
		if w > 0 && w <= 42 {
			if runes := len([]rune(face)); runes >= 4 {
				textSize = 11.5
			} else if runes == 3 {
				textSize = 12.5
			}
		}
		var content el.Element = el.Text(face).TextSize(textSize).Medium().MaxLines(1)
		if glyph != "" {
			content = icon(cx, glyph, 17, fg)
		}
		if name == "Keyboard" || name == "Hide keyboard" {
			content = el.Div().Name("Keyboard button face").W(el.Dp(w)).H(el.Dp(h)).Center().Child(content)
		}
		btn := control().ID(id).Name(name).H(el.Dp(h)).NoShrink().Rounded(radius).Bg(bg).TextColor(fg).Center().Selected(on)
		if preview {
			btn.ID("preview-" + id).Name("Preview " + name)
			if onSelectItem != nil && itemID != "" {
				btn.CursorPointer().Decorate(func(gtx core.C, draw func()) {
					draw()
					tag := s.dockPressTag("preview-" + itemID)
					defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
					defer pointer.PassOp{}.Push(gtx.Ops).Pop()
					event.Op(gtx.Ops, tag)
					for {
						ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
						if !ok {
							break
						}
						pe, ok := ev.(pointer.Event)
						if !ok {
							continue
						}
						switch pe.Kind {
						case pointer.Press:
							s.dockPressedID = itemID
							s.dockPressPos = pe.Position
						case pointer.Drag:
							if s.dockPressedID == itemID {
								dx := float64(pe.Position.X - s.dockPressPos.X)
								dy := float64(pe.Position.Y - s.dockPressPos.Y)
								if math.Hypot(dx, dy) > float64(gtx.Dp(8)) {
									s.dockPressedID = ""
								}
							}
						case pointer.Release:
							if s.dockPressedID == itemID {
								s.dockPressedID = ""
								onSelectItem(itemID)
							}
						case pointer.Cancel:
							if s.dockPressedID == itemID {
								s.dockPressedID = ""
							}
						}
					}
				})
			}
		} else {
			btn.OnClick(func() {
				if s.dockRepeatedID == id {
					s.dockRepeatedID = ""
					return
				}
				s.focusDock()
				fn()
			})
		}
		if w > 0 {
			btn.W(el.Dp(w))
		} else if kind == "page" && width < 260 && !preview {
			// Keep the group picker usable in a narrow landscape strip.
			btn.MinW(el.Dp(34)).Px(3)
		} else {
			btn.MinW(el.Dp(keyWidth)).Px(10)
		}
		btn.Child(content)
		if locked {
			// Crisp bottom indicator bar shows the modifier is double-tap locked.
			btn.Child(el.Div().Absolute().Bottom(3).Left(10).Right(10).H(el.Dp(2.5)).Rounded(2).Bg(colWhite))
		}
		if !preview {
			btn.Decorate(func(gtx core.C, draw func()) {
				draw()
				s.observeDockPress(gtx, id, repeatable, fn)
			})
		}
		return btn
	}

	idPrefix := "dock-"
	if preview {
		idPrefix = "preview-"
	}
	keyboardToggle := func(layer string) el.Element {
		if s.a.desktop {
			return nil
		}
		currentKind = "chrome"
		open := s.screen.keyboard
		if s.terminalView != nil {
			open = s.terminalView.keyboard
		}
		name, glyph := "Keyboard", "keyboard"
		if open {
			name, glyph = "Hide keyboard", "hidekbd"
		}
		return renderKey(layer, name, "", glyph, chromeWidth, open, false, false, func() {
			if t := s.terminalView; t != nil {
				if open {
					t.keyboard = false
					t.showKeyboard = false
					t.hideKeyboard = true
				} else {
					t.hideKeyboard = false
					t.showKeyboard = true
				}
				s.syncSSHKeyboard()
			} else {
				s.screen.setKeyboard(!open)
			}
		})
	}
	row := func(layerKey, name string, keys el.Element, trailing ...el.Element) el.Element {
		stripID := idPrefix + "strip-" + layerKey
		strip := el.Div().ID(stripID).W(el.Dp(0)).H(el.Dp(rowHeight)).Grow().
			ScrollX().Scrollbars(el.ScrollbarHidden).Child(keys)
		strip.Decorate(func(gtx core.C, draw func()) {
			draw()
			sx, vw, cw := cx.ScrollStateX(stripID)
			if overlay || cw <= vw+2 {
				return
			}
			maxSz := gtx.Constraints.Max
			fadeW := min(gtx.Dp(14), maxSz.X/4)
			if sx > 2 {
				for step := range 4 {
					x0 := step * fadeW / 4
					x1 := (step + 1) * fadeW / 4
					alpha := uint8(150 - step*36)
					paint.FillShape(gtx.Ops, color.NRGBA{R: palette.surface.R, G: palette.surface.G, B: palette.surface.B, A: alpha},
						clip.Rect(image.Rect(x0, 0, x1, maxSz.Y)).Op())
				}
			}
			if sx+vw < cw-2 {
				for step := range 4 {
					x0 := maxSz.X - (4-step)*fadeW/4
					x1 := maxSz.X - (3-step)*fadeW/4
					alpha := uint8(38 + step*36)
					dockBg := palette.surface
					paint.FillShape(gtx.Ops, color.NRGBA{R: dockBg.R, G: dockBg.G, B: dockBg.B, A: alpha},
						clip.Rect(image.Rect(x0, 0, x1, maxSz.Y)).Op())
				}
			}
		})
		rowEl := el.Div().ID(idPrefix + "row-" + layerKey).Name(name).Row().Items(el.Center).NoShrink().H(el.Dp(rowHeight)).
			Px(sideInset).Gap(keyGap).Child(strip)
		if !preview && layerKey != "main" && s.singleKeyRow(cx) {
			trailing = append(trailing, keyboardToggle(layerKey))
		}
		if len(trailing) > 0 {
			rowEl.Child(el.Div().W(el.Dp(1)).H(el.Dp(22)).Mx(4).NoShrink().Bg(palette.line))
			rowEl.Child(trailing...)
		}
		return rowEl
	}

	renderShortcutsRow := func() el.Element {
		list := pcShortcuts
		if s.terminalView != nil {
			list = sshShortcuts
		} else if s.conn.Proto == connection.ProtocolMac {
			list = macShortcuts
		}
		keys := el.Div().H(el.Dp(rowHeight)).Row().Items(el.Center).Gap(keyGap)
		for _, sc := range list {
			sc := sc
			currentItemID, currentKind = "", ""
			keys.Child(renderKey("shortcuts", sc.name, sc.face, "", 0, false, false, false, func() {
				s.sendDockShortcut(sc)
			}))
		}
		return row("shortcuts", "Keyboard layer shortcuts", keys)
	}

	renderRow := func(layer string) el.Element {
		if layer == "shortcuts" {
			return renderShortcutsRow()
		}
		if preview {
			if layer == "main" {
				layout = s.dockMainLayout(prefs, width, height)
			} else {
				layout = keyboardLayer(prefs, layer)
			}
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
			return renderKey(layer, k.name, k.face, glyph, keyWidth, s.dockLatched(k), s.dockLocked(k), dockKeyRepeatable(k), func() { s.sendDockKey(k) })
		}
		keys := el.Div().H(el.Dp(rowHeight)).Row().Items(el.Center).Gap(keyGap)
		split := len(layout)
		if layer == "main" {
			for split > 0 && (layout[split-1] == "extensions" || layout[split-1] == "keyboard" || layout[split-1] == "collapse") {
				split--
			}
		}
		var trailing []el.Element
		var pageTabs []el.Element
		flushPageTabs := func() {
			if len(pageTabs) == 0 {
				return
			}
			seg := el.Div().Row().Items(el.Center).Gap(3).P(3).Rounded(11).Bg(palette.editor).NoShrink().Child(pageTabs...)
			keys.Child(seg)
			pageTabs = nil
		}
		for index, id := range layout {
			item, _ := keyboardItemByID(id)
			currentItemID = id
			currentKind = ""
			var rendered el.Element
			switch {
			case item.character != 0:
				face := item.label
				w := keyWidth
				if layer == "numbers" && item.character >= '0' && item.character <= '9' {
					w = min(w, float32(math.Floor(float64((width-2*sideInset-9*keyGap)/10))))
				}
				repeatable := false
				if item.character == ' ' {
					face = "Space"
					w = 0
					repeatable = true
				}
				ch := item.character
				rendered = renderKey(layer, item.label, face, "", w, false, false, repeatable, func() {
					if t := s.terminalView; t != nil {
						t.sendAuxiliaryKey(ch)
					} else {
						s.screen.resetTextInput()
						s.screen.typeText(string(ch))
					}
				})
			case item.action == "primary":
				modifier := dockKey{"Alt", "Alt", 0, rfb.XKAltL, true}
				if s.conn.Proto == connection.ProtocolMac {
					modifier = dockKey{"⌘", "Cmd", 0, rfb.XKSuperL, true}
				}
				rendered = keyButton(modifier)
			case item.action == "input":
				rendered = renderKey(layer, "Input source", "中/英", "", keyWidth+4, false, false, false, s.switchDockInput)
			case item.action == "paste":
				rendered = renderKey(layer, "Paste", "Paste", "paste", keyWidth, false, false, false, s.pasteDock)
			case item.action == "pin":
				currentKind = "chrome"
				if s.terminalView == nil && prefs.KeyBarMode != "auto" {
					rendered = renderKey(layer, "Keep key bar open", "", "pin", keyWidth, s.screen.keyBarPinned, false, false, func() { s.setKeyBarPinned(!s.screen.keyBarPinned) })
				}
			case item.action == "extensions":
				currentKind = "chrome"
				rendered = renderKey(layer, "Keyboard extensions toggle", "", "more", chromeWidth, s.showExtra, false, false, func() {
					s.showExtra = !s.showExtra
					if !s.showExtra {
						s.showShortcuts, s.showNumbers, s.showSymbols, s.showFn, s.showMore = false, false, false, false, false
					} else if !s.showShortcuts && !s.showNumbers && !s.showSymbols && !s.showFn && !s.showMore {
						// 1-tap power shortcuts: expanding ••• immediately reveals
						// protocol-appropriate shortcuts (^C/^D/^Z or ⌘C/⌘V/⌘Space).
						s.showShortcuts = true
					}
					s.syncSSHKeyboard()
				})
			case item.action == "collapse":
				currentKind = "chrome"
				rendered = renderKey(layer, "Collapse key bar", "", "hide-toolbar-bottom", chromeWidth, false, false, false, s.collapseKeyboardDock)
			case item.action == "keyboard":
				rendered = keyboardToggle(layer)
			case item.action != "":
				currentKind = "page"
				name := map[string]string{
					"shortcuts": "Shortcuts",
					"numbers":   "Numbers",
					"symbols":   "Symbols",
					"fn":        "Function keys",
					"more":      "More keys",
				}[item.action]
				on := map[string]bool{
					"shortcuts": s.showShortcuts,
					"numbers":   s.showNumbers,
					"symbols":   s.showSymbols,
					"fn":        s.showFn,
					"more":      s.showMore,
				}[item.action]
				face := item.label
				if item.action == "more" {
					face = "Nav"
				}
				action := item.action
				rendered = renderKey(layer, name, face, "", 0, on, false, false, func() { s.toggleDockPage(action) })
			default:
				rendered = keyButton(item.key)
			}
			if rendered != nil {
				if index >= split {
					flushPageTabs()
					trailing = append(trailing, rendered)
				} else if currentKind == "page" && layer == "extra" {
					pageTabs = append(pageTabs, rendered)
				} else {
					if len(pageTabs) > 0 {
						flushPageTabs()
						keys.Child(el.Div().W(el.Dp(1)).H(el.Dp(20)).Mx(2).NoShrink().Bg(palette.line))
					}
					keys.Child(rendered)
				}
			}
		}
		flushPageTabs()
		if layer == "extra" && s.terminalView == nil && s.screen.manualClipboard {
			keys.Child(control().ID("copy-to-phone").Name("Copy to phone").W(el.Dp(96)).H(el.Dp(buttonSize)).NoShrink().Rounded(8).Bg(palette.editor).TextColor(palette.ink).Center().OnClick(s.copyRemoteToPhone).Child(el.Text("Copy to phone").TextSize(12)))
		}
		name := "Common keys"
		if layer != "main" {
			name = "Keyboard layer " + layer
		}
		return row(layer, name, keys, trailing...)
	}
	return renderRow(layer)
}

func (s *sessionView) keyboardDock(cx *el.Context) *el.DivEl {
	width, height := cx.ViewportSize()
	_, rowHeight := s.dockMetrics(width)
	twoRows := s.twoRowDock(cx)
	compactPages := twoRows && compactDockPages(width, height)
	floating := s.functionKeysFloat()
	if !s.a.desktop {
		// A tablet stays a tablet while the keyboard covers part of its window.
		// Use the full height through dismissal, until the viewport recovers.
		if width == s.dockViewport.X && height < s.dockViewport.Y {
			height = s.dockViewport.Y
		} else if floating {
			s.dockViewport = f32.Point{}
		} else {
			s.dockViewport = f32.Pt(width, height)
		}
	}
	// Keep a pending click in its originating session when the user switches tabs.
	column := el.Div().ID(fmt.Sprintf("session-key-dock-%p", s)).Name("Keyboard extensions").NoShrink()
	if !s.a.desktop && !s.overlayKeys() {
		if s.a.safeLeft > 0 || s.a.safeRight > 0 {
			column.Pl(s.a.safeLeft).Pr(s.a.safeRight)
		}
		column.Pb(s.dockBottomPadding())
	}
	prefs := s.a.store.PreferencesSnapshot()
	palette := dockPalette(isSSHSession(s), prefs)
	column.TextColor(palette.ink).Decorate(s.functionKeyBackground)
	var grip el.Element
	if s.overlayKeys() {
		width, grip = s.placeKeyBar(cx, column, prefs, palette)
		palette.field.A = 0
		palette.muted = palette.ink
	} else {
		column.Bg(palette.surface)
		column.Child(el.Div().Absolute().Top(0).Left(0).Right(0).H(el.Dp(1)).NoShrink().Bg(palette.divider))
	}
	if s.specialKeys {
		return column.Child(s.specialKeyPanel(cx, width, palette))
	}
	active := ""
	switch {
	case s.showShortcuts:
		active = "shortcuts"
	case s.showNumbers:
		active = "numbers"
	case s.showSymbols:
		active = "symbols"
	case s.showFn:
		active = "fn"
	case s.showMore:
		active = "more"
	}
	mainWidth := width
	if grip != nil {
		mainWidth -= keyGripWidth
	}
	main := s.dockMainLayout(prefs, mainWidth, height)
	var extraKeys []string
	if s.showExtra {
		extraKeys = keyboardLayer(prefs, "extra")
	}
	var page []string
	if active != "" && active != "shortcuts" {
		page = keyboardLayer(prefs, active)
	}
	if !s.a.desktop && !s.singleKeyRow(cx) && (s.showExtra || active != "") {
		if compactPages && active != "" {
			// The picker replaces the active page in this mode.
			extraKeys = nil
		}
		extraKeys, page = distinctDockKeys(main, extraKeys, page, s.conn.Proto)
	}
	row := func(layer string, w float32) el.Element {
		layout := page
		switch layer {
		case "main":
			layout = main
		case "extra":
			layout = extraKeys
		}
		return s.keyboardRowInteractive(cx, prefs, layer, w, height, false, layout, nil)
	}
	renderRow := func(layer string) el.Element {
		if grip != nil && width >= 600 && !compactPages {
			return el.Div().Pl(keyGripWidth).Child(row(layer, width-keyGripWidth))
		}
		return row(layer, width)
	}
	// A landscape phone can have only a few terminal lines above the IME.
	// Navigate layers in the same row rather than covering the prompt.
	if s.singleKeyRow(cx) && (active != "" || s.showExtra) {
		layer, name := active, "Choose key group"
		if layer == "" {
			layer, name = "extra", "Back to common keys"
		}
		back := control().Name(name).Size(el.Dp(36)).NoShrink().Rounded(10).Bg(palette.field).Center().OnClick(func() {
			if active != "" {
				s.toggleDockPage(active)
			} else {
				s.showExtra = false
				s.syncSSHKeyboard()
				s.focusDock()
			}
		}).Child(icon(cx, "hide-toolbar-left", 17, palette.ink))
		return column.Child(el.Div().Row().Items(el.Center).H(el.Dp(rowHeight)).Child(grip, back,
			el.Div().W(el.Dp(0)).Grow().Child(row(layer, width-keyGripWidth-36))))
	}
	if extraHeight := s.keyboardDockHeight(cx) - rowHeight; extraHeight > 0 {
		extra := el.Div().ID("dock-extra-stack")
		if twoRows && !compactPages && active != "" && active != "shortcuts" && len(page) == 0 {
			extra.Child(renderRow("extra"))
		} else if twoRows && !compactPages && active != "" && s.showExtra && len(extraKeys) > 0 {
			// Keep both strips independently scrollable. The selected group
			// changes only the right strip, leaving the common row in place.
			available := width
			if !s.overlayKeys() {
				available -= s.a.safeLeft + s.a.safeRight
			}
			// Allow all ten digits to fit without narrowing tablet keys.
			digits := float32(2*8 + 10*dockKeyWidth + 9*2)
			if height < 420 {
				digits = 2*8 + 10*38 + 9*2
			}
			groups := min(500, float32(24+54*len(extraKeys)), available*0.45, max(available*0.30, available-digits-1))
			keys := max(1, available-groups-1)
			extra.Child(el.Div().Row().Items(el.Center).Child(
				el.Div().W(el.Dp(groups)).NoShrink().Child(row("extra", groups)),
				el.Div().W(el.Dp(1)).H(el.Dp(22)).NoShrink().Bg(palette.line),
				el.Div().W(el.Dp(0)).Grow().Child(row(active, keys)),
			))
		} else if compactPages && active != "" && s.showExtra {
			label := map[string]string{"shortcuts": "Keys", "numbers": "123", "symbols": "#+=", "fn": "Fn", "more": "Nav"}[active]
			if slices.Contains(main, active) {
				label = ""
			}
			back := control().Name("Choose key group").W(el.Dp(62)).H(el.Dp(40)).NoShrink().Row().Gap(3).Items(el.Center).Justify(el.Center).
				Rounded(8).TextColor(palette.ink).Bg(palette.field).CursorPointer().OnClick(func() {
				s.showShortcuts, s.showNumbers, s.showSymbols, s.showFn, s.showMore = false, false, false, false, false
				s.syncSSHKeyboard()
			}).Child(icon(cx, "hide-toolbar-left", 14, palette.muted), el.Text(label).TextSize(13).Medium())
			extra.Child(el.Div().Row().Items(el.Center).Pl(8).Child(back, el.Div().W(el.Dp(0)).Grow().
				Child(row(active, width-70))))
		} else {
			if active != "" {
				extra.Child(renderRow(active))
			}
			if s.showExtra && len(extraKeys) > 0 {
				extra.Child(renderRow("extra"))
			}
		}
		// A vertical scroller can grab a slightly diagonal swipe even with
		// no overflow. Only register it if another row really is hidden.
		stack := el.Div().ID("dock-extra-scroll").Name("Additional keyboard rows").H(el.Dp(extraHeight)).NoShrink()
		if !twoRows && active != "" && s.showExtra && extraHeight < 2*rowHeight {
			stack.ScrollY().Scrollbars(el.ScrollbarHidden)
		}
		column.Child(stack.Child(extra))
		column.Child(el.Div().Absolute().Bottom(rowHeight).Left(8).Right(8).H(el.Dp(0.5)).NoShrink().Bg(palette.divider))
	}
	if grip != nil {
		return column.Child(el.Div().ID("floating-key-row").Row().Items(el.Center).H(el.Dp(rowHeight)).NoShrink().Child(grip, el.Div().W(el.Dp(0)).Grow().Child(row("main", width-keyGripWidth))))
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
	mods := t.auxiliaryMods | t.lockedMods
	if t.ctrl {
		mods |= uv.ModCtrl
	}
	return mods
}

const inputHintDuration = 3 * time.Second

func (s *sessionView) switchDockInput() {
	if s.terminalView == nil {
		s.screen.switchInput(s.conn.InputSwitchKey())
		return
	}
	// A later tap supersedes any result still queued by UIKit.
	until := time.Now().Add(inputHintDuration)
	s.inputHint, s.inputHintUntil = "", until
	if s.a.switchInputSource == nil {
		s.inputHint = "Use the system keyboard’s language key to switch input."
		return
	}
	s.a.switchInputSource(func(err error) {
		if err != nil {
			// UIKit calls back on its main thread. Updating Keel there can
			// synchronously wake the window while it waits for UIKit to return.
			go core.Update(func() {
				if s.a.sess == s && s.inputHintUntil == until {
					s.inputHint = err.Error()
				}
			})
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
