package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/mirage/internal/connection"
	"math"
	"slices"
)

func (s *settings) setKeyboardLayout(keys []string) {
	if s.keyboardLayer != "" && s.keyboardLayer != "main" {
		if s.prefs.KeyboardLayers == nil {
			s.prefs.KeyboardLayers = map[string][]string{}
		}
		s.prefs.KeyboardLayers[s.keyboardLayer] = slices.Clone(keys)
		return
	}
	s.prefs.KeyboardCustom = true
	s.prefs.KeyboardLayoutVersion = 1
	s.prefs.KeyboardKeys = slices.Clone(keys)
}
func (s *settings) moveKeyboardKey(id string, delta int) {
	keys := keyboardLayer(s.prefs, s.keyboardLayer)
	i := slices.Index(keys, id)
	j := i + delta
	if i < 0 || j < 0 || j >= len(keys) {
		return
	}
	keys[i], keys[j] = keys[j], keys[i]
	s.setKeyboardLayout(keys)
}
func (s *settings) keyboardPage(cx *el.Context) el.Element {
	width, height := cx.ViewportSize()
	w, h, radius := min(760, width-32), min(900, height-32), float32(16)
	if width < 600 || height < 500 {
		w, h, radius = width, height, 0
	}
	keys := keyboardLayer(s.prefs, s.keyboardLayer)
	textScale := max(float32(1), cx.TextScale())
	chooserColumns := max(1, min(3, int((w-32)/(110*textScale))))
	chooser := el.Div().Grid(chooserColumns).Gap(6)
	compact := width < 600 || height < 500
	controlHeight, itemWidth, baseCellHeight, cellPadding, removeSize, spacing := float32(44), float32(150), float32(64), float32(12), float32(44), float32(12)
	if compact {
		controlHeight, itemWidth, baseCellHeight, cellPadding, removeSize, spacing = 36, 140, 44, 8, 32, 8
	}
	if compact {
		chooser.Row()
	}
	for _, layer := range keyboardLayerChoices {
		selected := s.keyboardLayer == layer.id || (s.keyboardLayer == "" && layer.id == "main")
		choice := choiceControl(selected, false).Name("Edit keyboard layer " + layer.id).MinH(el.Dp(controlHeight)).Py(6).Px(8).Rounded(7).Center().OnClick(func() { s.keyboardLayer = layer.id }).Child(el.Text(keyboardLayerTitle(layer.id)).TextSize(13))
		if compact {
			choice.NoShrink().MinW(el.Dp(88 * textScale))
		}
		chooser.Child(choice)
	}
	var categories el.Element = chooser
	var guidance el.Element
	if compact {
		categories = el.Div().NoShrink().ScrollX().Child(chooser)
	} else {
		guidance = el.Text("Choose a row, then arrange its keys. Extra keys and pages open above the main row.").TextSize(12).TextColor(colMuted)
	}
	// Render the selected layer using the same sizing and pinned controls as a
	// connection. Preview controls have no input or navigation handlers.
	proto := connection.ProtocolMac
	if s.a.sess != nil {
		proto = s.a.sess.conn.Proto
	}
	preview := &sessionView{a: s.a, conn: connection.Profile{Proto: proto}, screen: &screen{}}
	if proto == connection.ProtocolSSH {
		preview.terminalView = &terminalView{}
	}
	layer := s.keyboardLayer
	if layer == "" {
		layer = "main"
	}
	panel := el.Div().Name("Keyboard layout preview").NoShrink().Bg(colChrome).Rounded(8).
		Child(preview.keyboardRow(cx, s.prefs, layer, w-32, height, true))
	columns := max(1, int((w-32)/(itemWidth*textScale)))
	cellHeight := float32(math.Ceil(float64(max(baseCellHeight, 44*textScale))))
	cellWidth := (w - 32 - float32(columns-1)*6) / float32(columns)
	list := el.Div().Name("Keyboard arrangement grid").Grid(columns).Gap(6).
		DragAccept(func(float32, float32) bool { return true }).OnDrag(func(ev el.DragEvent) {
		col, row := int(ev.X/(cellWidth+6)), int(ev.Y/(cellHeight+6))
		target := row*columns + col
		switch ev.Kind {
		case el.DragStart:
			s.keyboardDragging = ev.X >= 0 && ev.Y >= 0 && target >= 0 && target < len(keys)
			s.keyboardDrag, s.keyboardTarget = target, target
		case el.DragMove:
			if s.keyboardDragging {
				s.keyboardTarget = max(0, min(len(keys)-1, target))
			}
		case el.DragEnd:
			if s.keyboardDragging && !ev.Canceled {
				from, to := s.keyboardDrag, max(0, min(len(keys)-1, target))
				current := keyboardLayer(s.prefs, s.keyboardLayer)
				if from < len(current) && to < len(current) && from != to {
					id := current[from]
					current = slices.Delete(current, from, from+1)
					current = slices.Insert(current, to, id)
					s.setKeyboardLayout(current)
				}
			}
			s.keyboardDragging = false
		}
	})
	for i, id := range keys {
		item, _ := keyboardItemByID(id)
		cell := el.Div().ID("layout-" + id).Name("Layout key " + id).H(el.Dp(cellHeight)).Rounded(8).Bg(colSurface).Row().Items(el.Center).Pl(cellPadding).Pr(2).Gap(2)
		if s.keyboardDragging && (i == s.keyboardDrag || i == s.keyboardTarget) {
			cell.Bg(colChromeHi).Border(2, colAccent)
		}
		cell.Child(el.Text(keyboardItemTitle(item)).TextSize(13).Grow())
		cell.Child(control().Name("Remove " + id).Size(el.Dp(removeSize)).NoShrink().Center().OnClick(func() {
			current := keyboardLayer(s.prefs, s.keyboardLayer)
			if n := slices.Index(current, id); n >= 0 {
				s.setKeyboardLayout(slices.Delete(current, n, n+1))
			}
		}).Child(icon(cx, "close", 12, colMuted)))
		list.Child(cell)
	}
	if len(keys) == 0 {
		list.Child(el.Text("This layer is empty. Add keys below.").TextSize(13).TextColor(colMuted))
	}
	presets := el.Div().Grid(chooserColumns).Gap(6)
	for _, preset := range []struct{ id, label string }{{"numbers", "Add 0–9"}, {"symbols", "Add symbols"}, {"fn", "Add F1–F12"}} {
		presets.Child(kit.Button(preset.label, func() {
			keys := keyboardLayer(s.prefs, s.keyboardLayer)
			for _, id := range defaultKeyboardLayer(preset.id) {
				if !slices.Contains(keys, id) {
					keys = append(keys, id)
				}
			}
			s.setKeyboardLayout(keys)
		}).Size(controlHeight).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx))
	}
	availableColumns := max(1, min(3, int((w-32)/(itemWidth*textScale))))
	available := el.Div().Grid(availableColumns).Gap(6)
	for _, item := range keyboardItems {
		if slices.Contains(keys, item.id) {
			continue
		}
		available.Child(control().Name("Add " + item.id).MinH(el.Dp(controlHeight)).Py(6).Px(10).Rounded(8).Bg(colSurface).Center().OnClick(func() {
			current := keyboardLayer(s.prefs, s.keyboardLayer)
			s.setKeyboardLayout(append(current, item.id))
		}).Child(el.Text("+ " + keyboardItemTitle(item)).TextSize(13)))
	}
	return el.Div().Name("Keyboard layout settings").W(el.Dp(w)).H(el.Dp(h)).Rounded(radius).Bg(colGround).TextColor(colInk).Child(
		el.Div().Name("Keyboard layout header").NoShrink().Px(16).Py(12).Child(el.Text("Keyboard Layout").TextSize(20).Bold()),
		el.Div().Name("Keyboard layout content").H(el.Dp(0)).Grow().ScrollY().Px(16).Pb(16).Gap(spacing).Child(
			categories, panel, guidance,
			el.Text("Keys in this layer · first to last").TextSize(14).Medium(), list,
			el.Text("Drag keys between grid cells to reorder. Tap × to remove a key.").TextSize(12).TextColor(colMuted),
			el.Text("Add keys").TextSize(14).Medium(), presets, available,
			kit.Button("Restore default layout", func() {
				if s.keyboardLayer == "" || s.keyboardLayer == "main" {
					s.prefs.KeyboardCustom = false
					s.prefs.KeyboardKeys = nil
				} else {
					delete(s.prefs.KeyboardLayers, s.keyboardLayer)
				}
			}).Size(controlHeight).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx),
			el.Text(s.err).TextSize(13),
		),
		el.Div().NoShrink().Px(16).Py(spacing).Row().Justify(el.End).Gap(10).Child(
			kit.Button("Back to Settings", func() { s.keyboard = false }).Size(controlHeight).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx),
			kit.Button("Save", s.save).Size(controlHeight).Appearance(quietButtonAppearance).Render(cx),
		),
	)
}

func keyboardLayerTitle(id string) string {
	switch id {
	case "main":
		return "Main row"
	case "extra":
		return "Extra keys"
	case "numbers":
		return "Numbers"
	case "symbols":
		return "Symbols"
	case "fn":
		return "Function keys"
	case "more":
		return "Navigation"
	}
	return id
}

func keyboardItemTitle(item keyboardItem) string {
	switch item.id {
	case "extensions":
		return "Extra keys"
	case "collapse":
		return "Hide key bar"
	case "keyboard":
		return "Keyboard"
	}
	return item.label
}
