package ui

import (
	"image"
	"image/color"
	"math"
	"slices"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
	"github.com/dyike/mirage/internal/store"
	"github.com/dyike/mirage/internal/systemclipboard"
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
	remoteMods     []uint32
	remoteKey      uint32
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
	{id: "cmd-c", name: "⌘C", face: "⌘C", remoteMods: []uint32{rfb.XKSuperL}, remoteKey: 'c'},
	{id: "cmd-v", name: "⌘V", face: "⌘V", remoteMods: []uint32{rfb.XKSuperL}, remoteKey: 'v'},
	{id: "cmd-x", name: "⌘X", face: "⌘X", remoteMods: []uint32{rfb.XKSuperL}, remoteKey: 'x'},
	{id: "cmd-z", name: "⌘Z", face: "⌘Z", remoteMods: []uint32{rfb.XKSuperL}, remoteKey: 'z'},
	{id: "cmd-a", name: "⌘A", face: "⌘A", remoteMods: []uint32{rfb.XKSuperL}, remoteKey: 'a'},
	{id: "cmd-space", name: "⌘Space", face: "⌘Space", remoteMods: []uint32{rfb.XKSuperL}, remoteKey: ' '},
	{id: "cmd-tab", name: "⌘Tab", face: "⌘Tab", remoteMods: []uint32{rfb.XKSuperL}, remoteKey: rfb.XKTab},
	{id: "cmd-w", name: "⌘W", face: "⌘W", remoteMods: []uint32{rfb.XKSuperL}, remoteKey: 'w'},
}

var pcShortcuts = []dockShortcut{
	{id: "ctrl-c", name: "Ctrl+C", face: "Ctrl+C", remoteMods: []uint32{rfb.XKControlL}, remoteKey: 'c'},
	{id: "ctrl-v", name: "Ctrl+V", face: "Ctrl+V", remoteMods: []uint32{rfb.XKControlL}, remoteKey: 'v'},
	{id: "ctrl-x", name: "Ctrl+X", face: "Ctrl+X", remoteMods: []uint32{rfb.XKControlL}, remoteKey: 'x'},
	{id: "ctrl-z", name: "Ctrl+Z", face: "Ctrl+Z", remoteMods: []uint32{rfb.XKControlL}, remoteKey: 'z'},
	{id: "ctrl-a", name: "Ctrl+A", face: "Ctrl+A", remoteMods: []uint32{rfb.XKControlL}, remoteKey: 'a'},
	{id: "alt-tab", name: "Alt+Tab", face: "Alt+Tab", remoteMods: []uint32{rfb.XKAltL}, remoteKey: rfb.XKTab},
	{id: "win", name: "Win", face: "Win", remoteKey: rfb.XKSuperL},
	{id: "ctrl-alt-del", name: "Ctrl+Alt+Del", face: "Ctrl+Alt+Del", remoteMods: []uint32{rfb.XKControlL, rfb.XKAltL}, remoteKey: rfb.XKDelete},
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

func (s *sessionView) stopDockRepeat() {
	if s.dockRepeatStop != nil {
		s.dockRepeatStop()
		s.dockRepeatStop = nil
	}
}

func (s *sessionView) startDockRepeat(id string, fire func()) {
	s.stopDockRepeat()
	done := make(chan struct{})
	var stopped bool
	s.dockRepeatStop = func() {
		if !stopped {
			stopped = true
			close(done)
		}
	}
	go func() {
		timer := time.NewTimer(dockRepeatDelay)
		defer timer.Stop()
		select {
		case <-done:
			return
		case <-timer.C:
		}
		core.Update(func() {
			select {
			case <-done:
				return
			default:
			}
			if s.dockPressedID == id {
				s.dockRepeatedID = id
				s.focusDock()
				fire()
			}
		})
		ticker := time.NewTicker(dockRepeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				core.Update(func() {
					select {
					case <-done:
						return
					default:
					}
					if s.dockPressedID == id {
						s.dockRepeatedID = id
						s.focusDock()
						fire()
					}
				})
			}
		}
	}()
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
			s.stopDockRepeat()
			s.dockPressedID = id
			s.dockPressPos = pe.Position
			s.dockRepeatedID = ""
			s.triggerDockHaptic()
			if repeatable && onRepeat != nil {
				s.startDockRepeat(id, onRepeat)
			}
		case pointer.Drag, pointer.Move:
			if s.dockPressedID == id {
				dx := float64(pe.Position.X - s.dockPressPos.X)
				dy := float64(pe.Position.Y - s.dockPressPos.Y)
				if math.Hypot(dx, dy) > float64(gtx.Dp(10)) {
					s.dockPressedID = ""
					s.dockRepeatedID = ""
					s.stopDockRepeat()
				}
			}
		case pointer.Release, pointer.Cancel:
			if pe.Kind == pointer.Cancel && s.dockRepeatedID == id {
				s.dockRepeatedID = ""
			}
			if s.dockPressedID == id {
				s.dockPressedID = ""
				s.stopDockRepeat()
			}
		}
	}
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
	keys := make([]rfb.Key, 0, len(sc.remoteMods)*2+2)
	for _, mod := range sc.remoteMods {
		keys = append(keys, rfb.Key{Keysym: mod, Down: true})
	}
	keys = append(keys, rfb.Key{Keysym: sc.remoteKey, Down: true}, rfb.Key{Keysym: sc.remoteKey})
	for i := len(sc.remoteMods) - 1; i >= 0; i-- {
		keys = append(keys, rfb.Key{Keysym: sc.remoteMods[i]})
	}
	s.screen.sendTypedKeys(keys)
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

func (s *sessionView) keyboardRow(cx *el.Context, prefs store.Preferences, layer string, width, height float32, preview bool) el.Element {
	return s.keyboardRowInteractive(cx, prefs, layer, width, height, preview, "", nil)
}

func (s *sessionView) keyboardRowInteractive(cx *el.Context, prefs store.Preferences, layer string, width, height float32, preview bool, selectedItemID string, onSelectItem func(string)) el.Element {
	buttonSize, rowHeight := keyboardDockMetrics(width)
	keyWidth, keyGap, sideInset := float32(dockKeyWidth), float32(4), float32(4)
	if width < 600 {
		keyGap, sideInset = 6, 3
		keyWidth = float32(math.Floor(float64((width - 2*sideInset - 9*keyGap) / 10)))
	} else if height > 0 && height < 420 {
		// Landscape phones are wider than 600 dp but still phone-sized:
		// keep key widths compact instead of stretching to tablet 44 dp tiles.
		keyWidth = 36
	}

	var currentItemID string
	var currentKind string // "", "page", "chrome"

	renderKey := func(layer, name, face, glyph string, w float32, on, locked, repeatable bool, fn func()) el.Element {
		id := "dock-" + layer + "-" + name
		itemID := currentItemID
		kind := currentKind
		pressed := s.dockPressedID == id
		bg, fg := colChromeKey, colOnChrome
		if kind == "chrome" {
			bg = theme.RGB(0x24262B)
		} else if kind == "page" {
			bg = theme.RGB(0x343740)
		}
		if pressed && !on {
			bg = colChromeHi
		}
		if on {
			bg, fg = colOnChrome, colChrome
		}
		textSize := float32(12)
		if w > 0 && w <= 38 {
			if runes := len([]rune(face)); runes >= 4 {
				textSize = 10
			} else if runes == 3 {
				textSize = 11
			}
		}
		var content el.Element = el.Text(face).TextSize(textSize).Medium().MaxLines(1)
		if glyph != "" {
			content = icon(cx, glyph, 16, fg)
		}
		if name == "Keyboard" || name == "Hide keyboard" {
			content = el.Div().Name("Keyboard button face").W(el.Dp(w)).H(el.Dp(buttonSize)).Center().Child(content)
		}
		btn := control().ID(id).Name(name).H(el.Dp(buttonSize)).NoShrink().Rounded(8).Bg(bg).TextColor(fg).Center().Selected(on)
		if kind == "page" && !on {
			btn.Border(1, theme.RGB(0x454954))
		} else if kind == "chrome" && !on {
			btn.Border(1, theme.RGB(0x32353D))
		}
		if preview {
			btn.ID("preview-" + id).Name("Preview " + name)
			if selectedItemID != "" && itemID == selectedItemID {
				btn.Bg(theme.RGB(0x384661)).Border(2, colAccent)
			}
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
		} else {
			btn.MinW(el.Dp(keyWidth)).Px(10)
		}
		btn.Child(content)
		if locked {
			// Crisp bottom indicator bar shows the modifier is double-tap locked.
			btn.Child(el.Div().Absolute().Bottom(3).Left(10).Right(10).H(el.Dp(2.5)).Rounded(2).Bg(colOnline))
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
	row := func(layerKey, name string, keys el.Element, trailing ...el.Element) el.Element {
		stripID := idPrefix + "strip-" + layerKey
		strip := el.Div().ID(stripID).W(el.Dp(0)).H(el.Dp(rowHeight)).Grow().
			ScrollX().Scrollbars(el.ScrollbarHidden).Child(keys)
		strip.Decorate(func(gtx core.C, draw func()) {
			draw()
			sx, vw, cw := cx.ScrollStateX(stripID)
			if cw <= vw+2 {
				return
			}
			maxSz := gtx.Constraints.Max
			fadeW := min(gtx.Dp(14), maxSz.X/4)
			if sx > 2 {
				for step := range 4 {
					x0 := step * fadeW / 4
					x1 := (step + 1) * fadeW / 4
					alpha := uint8(150 - step*36)
					paint.FillShape(gtx.Ops, color.NRGBA{R: colChrome.R, G: colChrome.G, B: colChrome.B, A: alpha},
						clip.Rect(image.Rect(x0, 0, x1, maxSz.Y)).Op())
				}
			}
			if sx+vw < cw-2 {
				for step := range 4 {
					x0 := maxSz.X - (4-step)*fadeW/4
					x1 := maxSz.X - (3-step)*fadeW/4
					alpha := uint8(38 + step*36)
					paint.FillShape(gtx.Ops, color.NRGBA{R: colChrome.R, G: colChrome.G, B: colChrome.B, A: alpha},
						clip.Rect(image.Rect(x0, 0, x1, maxSz.Y)).Op())
				}
			}
		})
		return el.Div().ID(idPrefix + "row-" + layerKey).Name(name).Row().Items(el.Center).NoShrink().H(el.Dp(rowHeight)).
			Px(sideInset).Gap(keyGap).Child(strip).Child(trailing...)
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
		var layout []string
		if layer == "main" {
			isSSH := s.terminalView != nil || s.conn.Proto == connection.ProtocolSSH
			layout = keyboardLayoutFor(prefs, s.conn.Proto, isSSH)
			custom := prefs.KeyboardCustom
			if isSSH {
				custom = prefs.SSHKeyboardCustom || (prefs.KeyboardCustom && prefs.KeyboardLayoutVersion < 2)
			}
			if !s.a.desktop && !custom && width >= 600 {
				capacity := int((width - 2*sideInset + keyGap) / (keyWidth + keyGap))
				layout = keyboardWideLayout(layout, capacity)
			}
			// Keep collapse reachable even when a custom layout omits or moves it.
			layout = slices.DeleteFunc(layout, func(id string) bool { return id == "collapse" })
			at := len(layout)
			if at > 0 && layout[at-1] == "keyboard" {
				at--
			}
			layout = slices.Insert(layout, at, "collapse")
		} else {
			layout = keyboardLayer(prefs, layer)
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
		for index, id := range layout {
			item, _ := keyboardItemByID(id)
			currentItemID = id
			currentKind = ""
			var rendered el.Element
			switch {
			case item.character != 0:
				face := item.label
				w := keyWidth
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
				rendered = renderKey(layer, "Input source", "中/英", "", keyWidth, false, false, false, s.switchDockInput)
			case item.action == "paste":
				rendered = renderKey(layer, "Paste", "Paste", "paste", keyWidth, false, false, false, s.pasteDock)
			case item.action == "pin":
				currentKind = "chrome"
				if s.terminalView == nil {
					rendered = renderKey(layer, "Keep key bar open", "", "pin", keyWidth, s.screen.keyBarPinned, false, false, func() { s.setKeyBarPinned(!s.screen.keyBarPinned) })
				}
			case item.action == "extensions":
				currentKind = "chrome"
				rendered = renderKey(layer, "Keyboard extensions toggle", "", "more", keyWidth, s.showExtra, false, false, func() {
					s.showExtra = !s.showExtra
					if !s.showExtra {
						s.showShortcuts, s.showNumbers, s.showSymbols, s.showFn, s.showMore = false, false, false, false, false
					}
				})
			case item.action == "collapse":
				currentKind = "chrome"
				rendered = renderKey(layer, "Collapse key bar", "", "hide-toolbar-bottom", keyWidth, false, false, false, s.collapseKeyboardDock)
			case item.action == "keyboard":
				currentKind = "chrome"
				if !s.a.desktop {
					open := s.screen.keyboard
					if s.terminalView != nil {
						open = s.terminalView.keyboard
					}
					name, glyph := "Keyboard", "keyboard"
					if open {
						name, glyph = "Hide keyboard", "hidekbd"
					}
					rendered = renderKey(layer, name, "", glyph, keyWidth, open, false, false, func() {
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
				rendered = renderKey(layer, name, face, "", keyWidth, on, false, false, func() { s.toggleDockPage(action) })
			default:
				rendered = keyButton(item.key)
			}
			if rendered != nil {
				if index >= split {
					trailing = append(trailing, rendered)
				} else {
					keys.Child(rendered)
				}
			}
		}
		if layer == "extra" && s.terminalView == nil && s.screen.manualClipboard {
			keys.Child(control().ID("copy-to-phone").Name("Copy to phone").W(el.Dp(96)).H(el.Dp(buttonSize)).NoShrink().Rounded(8).Bg(colChromeKey).Center().OnClick(s.copyRemoteToPhone).Child(el.Text("Copy to phone").TextSize(12)))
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
	column := el.Div().ID("session-key-dock").Name("Keyboard extensions").NoShrink()
	if floating {
		// Tint the backing once so the key faces and labels stay opaque.
		tint := colChromeHi
		tint.A = 144
		column.Bg(tint).Decorate(s.functionKeyBackground)
	} else {
		column.Bg(colChrome)
	}
	prefs := s.a.store.PreferencesSnapshot()
	renderRow := func(layer string) el.Element { return s.keyboardRow(cx, prefs, layer, width, height, false) }
	_, rowHeight := keyboardDockMetrics(width)
	if extraHeight := s.keyboardDockHeight(cx) - rowHeight; extraHeight > 0 {
		extra := el.Div().ID("dock-extra-stack")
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
		if active != "" {
			extra.Child(renderRow(active))
		}
		if s.showExtra {
			extra.Child(renderRow("extra"))
		}
		column.Child(el.Div().ID("dock-extra-scroll").Name("Additional keyboard rows").H(el.Dp(extraHeight)).NoShrink().ScrollY().Child(extra))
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
