package ui

import (
	"fmt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
	"github.com/dyike/mirage/internal/store"
	"slices"
)

type keyboardItem struct {
	id, label string
	key       dockKey
	action    string
	character rune
}

var keyboardItems = func() []keyboardItem {
	items := []keyboardItem{}
	ids := []string{"escape", "tab", "ctrl", "left", "down", "up", "right"}
	for i, k := range dockCommon {
		items = append(items, keyboardItem{id: ids[i], label: k.name, key: k})
	}
	items = append(items,
		keyboardItem{id: "shift", label: "Shift", key: dockKey{"Shift", "Shift", 0, rfb.XKShiftL, true}},
		keyboardItem{id: "primary-modifier", label: "Alt / Command", action: "primary"},
		keyboardItem{id: "alt", label: "Alt / Option", key: dockKey{"Alt", "Alt", 0, rfb.XKAltL, true}},
		keyboardItem{id: "command", label: "Command / Super", key: dockKey{"Super", "Cmd", 0, rfb.XKSuperL, true}},
		keyboardItem{id: "input-source", label: "中/英", action: "input"},
	)
	navIDs := []string{"enter", "backspace", "home", "end", "page-up", "page-down", "insert", "delete"}
	for i, k := range dockNavigation {
		items = append(items, keyboardItem{id: navIDs[i], label: k.name, key: k})
	}
	for i := range 12 {
		name := fmt.Sprintf("F%d", i+1)
		items = append(items, keyboardItem{id: fmt.Sprintf("f%d", i+1), label: name, key: dockKey{name, name, uv.KeyF1 + rune(i), rfb.XKF1 + uint32(i), false}})
	}
	for _, p := range []struct{ id, label string }{
		{"collapse", "Collapse key bar"},
		{"extensions", "Expand / collapse extra keys"},
		{"keyboard", "Show / hide keyboard"},
		{"shortcuts", "Keys"},
		{"numbers", "123"},
		{"symbols", "#+="},
		{"fn", "Fn"},
		{"more", "Navigation"},
		{"paste", "Paste"},
		{"pin", "Keep key bar open"},
	} {
		items = append(items, keyboardItem{id: p.id, label: p.label, action: p.id})
	}
	for _, ch := range "1234567890" + commonKeyboardSymbols + moreKeyboardSymbols + " " {
		label := string(ch)
		if ch == ' ' {
			label = "Space"
		}
		items = append(items, keyboardItem{id: fmt.Sprintf("char-%x", ch), label: label, character: ch})
	}
	return items
}()
var defaultKeyboardKeys = []string{"escape", "tab", "ctrl", "primary-modifier", "shift", "left", "up", "down", "right", "input-source", "extensions", "collapse", "keyboard"}
var defaultSSHKeyboardKeys = []string{"escape", "tab", "ctrl", "left", "up", "down", "right", "char-7c", "char-2f", "char-2d", "char-7e", "shift", "primary-modifier", "input-source", "extensions", "collapse", "keyboard"}

func keyboardLayoutFor(p store.Preferences, proto string, isSSH bool) []string {
	if p.KeyboardCustom {
		return keyboardLayout(p)
	}
	if isSSH || proto == connection.ProtocolSSH {
		return slices.Clone(defaultSSHKeyboardKeys)
	}
	return slices.Clone(defaultKeyboardKeys)
}

func keyboardItemByID(id string) (keyboardItem, bool) {
	for _, item := range keyboardItems {
		if item.id == id {
			return item, true
		}
	}
	return keyboardItem{}, false
}
func keyboardLayout(p store.Preferences) []string {
	if !p.KeyboardCustom {
		return slices.Clone(defaultKeyboardKeys)
	}
	keys := []string{}
	for _, id := range p.KeyboardKeys {
		if _, ok := keyboardItemByID(id); ok && !slices.Contains(keys, id) {
			keys = append(keys, id)
		}
	}
	// Older saved layouts kept these two controls outside the editable list.
	if p.KeyboardLayoutVersion < 1 {
		for _, id := range []string{"extensions", "keyboard"} {
			if !slices.Contains(keys, id) {
				keys = append(keys, id)
			}
		}
	}
	return keys
}

var keyboardLayerChoices = []struct{ id, label string }{
	{"main", "1 · Always visible"}, {"extra", "2 · More"},
	{"numbers", "3 · Numbers"}, {"symbols", "3 · Symbols"}, {"fn", "3 · Fn"}, {"more", "3 · Navigation"},
}

func defaultKeyboardLayer(id string) []string {
	switch id {
	case "extra":
		return []string{"shortcuts", "numbers", "symbols", "fn", "more", "enter", "backspace", "paste", "command"}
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
func keyboardLayer(p store.Preferences, id string) []string {
	if id == "" || id == "main" {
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

// Fill spare slots in the default wide row with immediately useful keys.
// Keep the three dock controls together at the end, and never save this
// viewport-dependent projection back into the user's preferences.
func keyboardWideLayout(layout []string, capacity int) []string {
	at := len(layout)
	for at > 0 && (layout[at-1] == "extensions" || layout[at-1] == "collapse" || layout[at-1] == "keyboard") {
		at--
	}
	result := slices.Clone(layout)
	for _, id := range []string{"enter", "backspace", "home", "end", "delete", "page-up", "page-down", "alt", "fn", "numbers", "symbols"} {
		if len(result) >= capacity {
			break
		}
		if slices.Contains(result, id) {
			continue
		}
		result = slices.Insert(result, at, id)
		at++
	}
	return result
}
