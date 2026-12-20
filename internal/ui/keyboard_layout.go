package ui

import (
	"fmt"
	"slices"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

type keyboardItem struct {
	id, label, category string
	key                 dockKey
	action              string
	character           rune
}

var keyboardItems = func() []keyboardItem {
	items := []keyboardItem{}
	commonIDs := []string{"escape", "tab", "ctrl", "left", "down", "up", "right"}
	for i, k := range dockCommon {
		cat := "common"
		if i >= 3 {
			cat = "nav"
		}
		items = append(items, keyboardItem{id: commonIDs[i], label: k.name, category: cat, key: k})
	}
	items = append(items,
		keyboardItem{id: "shift", label: "Shift", category: "common", key: dockKey{"Shift", "Shift", 0, rfb.XKShiftL, true}},
		keyboardItem{id: "primary-modifier", label: "Alt / Command", category: "common", action: "primary"},
		keyboardItem{id: "alt", label: "Alt / Option", category: "common", key: dockKey{"Alt", "Alt", 0, rfb.XKAltL, true}},
		keyboardItem{id: "command", label: "Command / Super", category: "common", key: dockKey{"Super", "Cmd", 0, rfb.XKSuperL, true}},
		keyboardItem{id: "input-source", label: "中/英", category: "common", action: "input"},
	)
	navIDs := []string{"enter", "backspace", "home", "end", "page-up", "page-down", "insert", "delete"}
	for i, k := range dockNavigation {
		cat := "nav"
		if i < 2 {
			cat = "common"
		}
		items = append(items, keyboardItem{id: navIDs[i], label: k.name, category: cat, key: k})
	}
	for i := range 12 {
		name := fmt.Sprintf("F%d", i+1)
		items = append(items, keyboardItem{id: fmt.Sprintf("f%d", i+1), label: name, category: "fn", key: dockKey{name, name, uv.KeyF1 + rune(i), rfb.XKF1 + uint32(i), false}})
	}
	for _, p := range []struct{ id, label, cat string }{
		{"collapse", "Collapse key bar", "controls"},
		{"extensions", "Expand / collapse extra keys", "controls"},
		{"keyboard", "Show / hide keyboard", "controls"},
		{"shortcuts", "Keys", "pages"},
		{"numbers", "123", "pages"},
		{"symbols", "#+=", "pages"},
		{"fn", "Fn", "pages"},
		{"more", "Navigation", "pages"},
		{"paste", "Paste", "common"},
		{"pin", "Keep key bar open", "controls"},
	} {
		items = append(items, keyboardItem{id: p.id, label: p.label, category: p.cat, action: p.id})
	}
	for _, ch := range "1234567890" + commonKeyboardSymbols + moreKeyboardSymbols + " " {
		label := string(ch)
		cat := "symbols"
		if ch == ' ' {
			label = "Space"
			cat = "common"
		}
		items = append(items, keyboardItem{id: fmt.Sprintf("char-%x", ch), label: label, category: cat, character: ch})
	}
	return items
}()

var defaultKeyboardKeys = []string{"escape", "tab", "ctrl", "left", "down", "up", "right", "primary-modifier", "shift", "input-source", "extensions", "collapse", "keyboard"}
var defaultSSHKeyboardKeys = []string{"escape", "tab", "ctrl", "left", "up", "down", "right", "char-7c", "char-2f", "char-2d", "char-7e", "shift", "primary-modifier", "input-source", "extensions", "collapse", "keyboard"}

type keyboardPreset struct {
	id, label, hint string
	keys            []string
}

var desktopKeyboardPresets = []keyboardPreset{
	{
		id:    "desktop-standard",
		label: "Standard",
		hint:  "Modifiers, arrows & input switch",
		keys:  defaultKeyboardKeys,
	},
	{
		id:    "desktop-compact",
		label: "Compact",
		hint:  "Core keys fit phone without scrolling",
		keys:  []string{"escape", "ctrl", "primary-modifier", "tab", "enter", "backspace", "input-source", "extensions", "collapse", "keyboard"},
	},
	{
		id:    "desktop-coding",
		label: "Developer",
		hint:  "Adds Enter & Backspace beside arrows",
		keys:  []string{"escape", "tab", "ctrl", "primary-modifier", "shift", "left", "down", "up", "right", "enter", "backspace", "extensions", "collapse", "keyboard"},
	},
}

var sshKeyboardPresets = []keyboardPreset{
	{
		id:    "ssh-standard",
		label: "Standard",
		hint:  "Arrows + | / - ~ shell symbols",
		keys:  defaultSSHKeyboardKeys,
	},
	{
		id:    "ssh-vim",
		label: "Vim / Tmux",
		hint:  "Esc, Ctrl, : / | - & arrows",
		keys:  []string{"escape", "ctrl", "tab", "char-3a", "char-2f", "char-7c", "char-2d", "left", "down", "up", "right", "extensions", "collapse", "keyboard"},
	},
	{
		id:    "ssh-compact",
		label: "Compact",
		hint:  "Fast history & pipe symbols",
		keys:  []string{"escape", "tab", "ctrl", "up", "down", "char-7c", "char-2f", "char-2d", "extensions", "collapse", "keyboard"},
	},
}

func keyboardPresetsFor(profile string) []keyboardPreset {
	if profile == "ssh" {
		return sshKeyboardPresets
	}
	return desktopKeyboardPresets
}

func normalizeKeyboardKeys(raw []string, version int) []string {
	keys := []string{}
	for _, id := range raw {
		if _, ok := keyboardItemByID(id); ok && !slices.Contains(keys, id) {
			keys = append(keys, id)
		}
	}
	// Older saved layouts kept these two controls outside the editable list.
	if version < 1 {
		for _, id := range []string{"extensions", "keyboard"} {
			if !slices.Contains(keys, id) {
				keys = append(keys, id)
			}
		}
	}
	return keys
}

func keyboardLayout(p store.Preferences) []string {
	if !p.KeyboardCustom {
		return slices.Clone(defaultKeyboardKeys)
	}
	return normalizeKeyboardKeys(p.KeyboardKeys, p.KeyboardLayoutVersion)
}

func sshKeyboardLayout(p store.Preferences) []string {
	if p.SSHKeyboardCustom {
		return normalizeKeyboardKeys(p.SSHKeyboardKeys, max(1, p.KeyboardLayoutVersion))
	}
	// Legacy v1 preferences shared one custom layout across desktop and SSH.
	if p.KeyboardCustom && p.KeyboardLayoutVersion < 2 {
		return keyboardLayout(p)
	}
	return slices.Clone(defaultSSHKeyboardKeys)
}

func keyboardLayoutFor(p store.Preferences, proto string, isSSH bool) []string {
	if isSSH || proto == connection.ProtocolSSH {
		return sshKeyboardLayout(p)
	}
	return keyboardLayout(p)
}

func keyboardItemByID(id string) (keyboardItem, bool) {
	for _, item := range keyboardItems {
		if item.id == id {
			return item, true
		}
	}
	return keyboardItem{}, false
}

var keyboardLayerChoices = []struct{ id, label string }{
	{"main", "Main row"},
	{"extra", "Extra keys"},
	{"numbers", "Numbers"},
	{"symbols", "Symbols"},
	{"fn", "Function keys"},
	{"more", "Navigation"},
}

var keyboardAddCategories = []struct{ id, label string }{
	{"common", "Common"},
	{"nav", "Navigation"},
	{"fn", "Fn / More"},
	{"symbols", "123 & #+="},
}

func keyboardItemsForCategory(cat string) []keyboardItem {
	out := []keyboardItem{}
	for _, item := range keyboardItems {
		if item.id == "collapse" {
			// Collapse is always kept reachable in the dock; avoid fake add/remove.
			continue
		}
		match := item.category == cat
		if cat == "fn" && (item.category == "pages" || item.category == "controls") {
			match = true
		}
		if match {
			out = append(out, item)
		}
	}
	return out
}

func keyboardItemCap(item keyboardItem, proto string) (face, glyph string) {
	if item.character != 0 {
		if item.character == ' ' {
			return "␣", ""
		}
		return item.label, ""
	}
	switch item.action {
	case "primary":
		if proto == connection.ProtocolMac {
			return "Cmd", "key-command"
		}
		return "Alt", ""
	case "input":
		return "中/英", ""
	case "paste":
		return "Paste", "paste"
	case "pin":
		return "Pin", "pin"
	case "extensions":
		return "···", "more"
	case "collapse":
		return "∨", "hide-toolbar-bottom"
	case "keyboard":
		return "⌨", "keyboard"
	case "more":
		return "Nav", ""
	case "shortcuts", "numbers", "symbols", "fn":
		return item.label, ""
	}
	switch item.key.remote {
	case rfb.XKReturn:
		return "↵", "key-enter"
	case rfb.XKBackSpace:
		return "⌫", "key-backspace"
	case rfb.XKShiftL:
		return "⇧", "key-shift"
	case rfb.XKSuperL:
		return "⌘", "key-command"
	case rfb.XKControlL:
		if proto == connection.ProtocolMac {
			return "⌃", "key-control"
		}
		return "Ctrl", ""
	case rfb.XKAltL:
		if proto == connection.ProtocolMac {
			return "⌥", "key-option"
		}
		return "Alt", ""
	}
	return item.key.face, ""
}

func defaultKeyboardLayer(id string) []string {
	switch id {
	case "extra":
		return []string{"shortcuts", "numbers", "symbols", "fn", "more", "enter", "backspace", "delete", "paste", "command"}
	case "numbers", "symbols":
		chars := "1234567890"
		if id == "symbols" {
			chars = commonKeyboardSymbols + moreKeyboardSymbols
		}
		keys := []string{}
		for _, ch := range chars {
			keys = append(keys, fmt.Sprintf("char-%x", ch))
		}
		return keys
	case "fn":
		keys := []string{}
		for i := range 12 {
			keys = append(keys, fmt.Sprintf("f%d", i+1))
		}
		return keys
	case "more":
		return []string{"home", "end", "page-up", "page-down", "insert", "delete", "alt", "command", "pin"}
	}
	return nil
}

func keyboardLayerFor(p store.Preferences, profile, id string) []string {
	if id == "" || id == "main" {
		if profile == "ssh" {
			return sshKeyboardLayout(p)
		}
		return keyboardLayout(p)
	}
	keys, ok := p.KeyboardLayers[id]
	if !ok {
		return defaultKeyboardLayer(id)
	}
	result := []string{}
	for _, key := range keys {
		if _, ok := keyboardItemByID(key); ok && !slices.Contains(result, key) {
			result = append(result, key)
		}
	}
	return result
}

func keyboardLayer(p store.Preferences, id string) []string {
	return keyboardLayerFor(p, "desktop", id)
}

// Resolve the actual main row before allocating any secondary keys.
func (s *sessionView) dockMainLayout(p store.Preferences, width, height float32) []string {
	ssh := isSSHSession(s)
	layout := keyboardLayoutFor(p, s.conn.Proto, ssh)
	custom := p.KeyboardCustom
	if ssh {
		custom = p.SSHKeyboardCustom || (p.KeyboardCustom && p.KeyboardLayoutVersion < 2)
	}
	if !s.a.desktop && !custom && width >= 600 {
		keyWidth := float32(dockKeyWidth)
		if height > 0 && height < 420 {
			keyWidth = 38
		}
		capacity := int((width - 2*8 + 2) / (keyWidth + 2))
		layout = keyboardWideLayout(layout, capacity, s.conn.Proto)
	}
	// A saved primary modifier can alias an explicit Alt or Command.
	if custom && !s.a.desktop {
		layout = uniqueDockKeys(layout, s.conn.Proto, make(map[string]bool))
	}
	// Keep collapse reachable even when a custom layout omits or moves it.
	layout = slices.DeleteFunc(layout, func(id string) bool { return id == "collapse" })
	at := len(layout)
	if at > 0 && layout[at-1] == "keyboard" {
		at--
	}
	return slices.Insert(layout, at, "collapse")
}

func dockKeyID(id, proto string) string {
	if id != "primary-modifier" {
		return id
	}
	if proto == connection.ProtocolMac {
		return "command"
	}
	return "alt"
}

// These lists are fresh projections, never the stored layout. A lone row
// must retain its keys, so filter only rows that are shown together.
func distinctDockKeys(main, extra, page []string, proto string) ([]string, []string) {
	seen := make(map[string]bool, len(main)+len(extra))
	for _, id := range main {
		seen[dockKeyID(id, proto)] = true
	}
	extra = uniqueDockKeys(extra, proto, seen)
	page = uniqueDockKeys(page, proto, seen)
	return extra, page
}

func uniqueDockKeys(keys []string, proto string, seen map[string]bool) []string {
	return slices.DeleteFunc(keys, func(id string) bool {
		id = dockKeyID(id, proto)
		if seen[id] {
			return true
		}
		seen[id] = true
		return false
	})
}

// Fill spare slots in the default wide row with immediately useful keys.
// Keep the three dock controls together at the end, and never save this
// viewport-dependent projection back into the user's preferences.
func keyboardWideLayout(layout []string, capacity int, proto string) []string {
	at := len(layout)
	for at > 0 && (layout[at-1] == "extensions" || layout[at-1] == "collapse" || layout[at-1] == "keyboard") {
		at--
	}
	result := slices.Clone(layout)
	for _, id := range []string{"enter", "backspace", "home", "end", "delete", "page-up", "page-down", "alt", "fn", "numbers", "symbols"} {
		if len(result) >= capacity {
			break
		}
		if slices.Contains(result, id) || (id == dockKeyID("primary-modifier", proto) && slices.Contains(result, "primary-modifier")) {
			continue
		}
		result = slices.Insert(result, at, id)
		at++
	}
	return result
}
