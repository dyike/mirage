package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/mirage/internal/rfb"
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
	w, h, radius := min(580, width-32), min(760, height-32), float32(16)
	if width < 600 {
		w, h, radius = width, height, 0
	}
	keys := keyboardLayer(s.prefs, s.keyboardLayer)
	chooser := el.Div().Grid(3).Gap(4)
	for _, layer := range keyboardLayerChoices {
		selected := s.keyboardLayer == layer.id || (s.keyboardLayer == "" && layer.id == "main")
		chooser.Child(choiceControl(selected, false).Name("Edit keyboard layer " + layer.id).H(el.Dp(36)).Px(8).Rounded(7).Center().OnClick(func() { s.keyboardLayer = layer.id }).Child(el.Text(layer.label).TextSize(12)))
	}
	preview := el.Div().Row().Gap(4).P(6)
	for _, id := range keys {
		item, _ := keyboardItemByID(id)
		label := item.label
		if item.character == ' ' {
			label = "Space"
		}
		if item.key.face != "" {
			label = item.key.face
		}
		if id == "primary-modifier" {
			label = "Alt/Cmd"
		}
		var face el.Element = el.Text(label).TextSize(12)
		glyph := map[uint32]string{rfb.XKShiftL: "key-shift", rfb.XKSuperL: "key-command", rfb.XKReturn: "key-enter", rfb.XKBackSpace: "key-backspace"}[item.key.remote]
		if id == "extensions" {
			glyph = "more"
		}
		if id == "collapse" {
			glyph = "hide-toolbar-bottom"
		}
		if id == "keyboard" {
			glyph = "hidekbd"
		}
		if glyph != "" {
			face = icon(cx, glyph, 16, colOnChrome)
		}
		preview.Child(el.Div().Name("Preview " + id).NoShrink().MinW(el.Dp(36)).H(el.Dp(36)).Px(6).Rounded(6).Bg(colChromeKey).TextColor(colOnChrome).Center().Child(face))
	}
	panel := el.Div().Name("Keyboard layout preview").NoShrink().Bg(colChrome).Rounded(8).Row().Items(el.Center).Child(
		el.Div().W(el.Dp(0)).Grow().ScrollX().Child(preview),
	)
	columns := max(3, int((w-32)/100))
	cellWidth := (w - 32 - float32(columns-1)*6) / float32(columns)
	list := el.Div().Name("Keyboard arrangement grid").Grid(columns).Gap(6).
		DragAccept(func(float32, float32) bool { return true }).OnDrag(func(ev el.DragEvent) {
		col, row := int(ev.X/(cellWidth+6)), int(ev.Y/62)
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
		cell := el.Div().ID("layout-" + id).Name("Layout key " + id).H(el.Dp(56)).Rounded(8).Bg(colSurface).Center().P(4)
		if s.keyboardDragging && (i == s.keyboardDrag || i == s.keyboardTarget) {
			cell.Bg(colChromeHi).Border(2, colAccent)
		}
		cell.Child(el.Text(item.label).TextSize(12))
		cell.Child(control().Name("Remove " + id).Absolute().Right(0).Top(0).Size(el.Dp(24)).Center().OnClick(func() {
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
	presets := el.Div().Grid(3).Gap(6)
	for _, preset := range []struct{ id, label string }{{"numbers", "Add 0–9"}, {"symbols", "Add symbols"}, {"fn", "Add F1–F12"}} {
		presets.Child(kit.Button(preset.label, func() {
			keys := keyboardLayer(s.prefs, s.keyboardLayer)
			for _, id := range defaultKeyboardLayer(preset.id) {
				if !slices.Contains(keys, id) {
					keys = append(keys, id)
				}
			}
			s.setKeyboardLayout(keys)
		}).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx))
	}
	availableColumns := 2
	if w >= 520 {
		availableColumns = 3
	}
	available := el.Div().Grid(availableColumns).Gap(6)
	for _, item := range keyboardItems {
		if slices.Contains(keys, item.id) {
			continue
		}
		available.Child(control().Name("Add " + item.id).MinH(el.Dp(40)).Px(10).Rounded(8).Bg(colSurface).Center().OnClick(func() {
			current := keyboardLayer(s.prefs, s.keyboardLayer)
			s.setKeyboardLayout(append(current, item.id))
		}).Child(el.Text("+ " + item.label).TextSize(13)))
	}
	return el.Div().Name("Keyboard layout settings").W(el.Dp(w)).H(el.Dp(h)).Rounded(radius).Bg(colGround).TextColor(colInk).Child(
		s.header(cx, "Keyboard layout header", "Keyboard Layout"),
		el.Div().Px(16).Pb(10).NoShrink().Gap(8).Child(chooser, panel, el.Text("Mix keys and page buttons in every layer. More opens layer 2; page buttons open layer 3 above it.").TextSize(12).TextColor(colMuted)),
		el.Div().Name("Keyboard layout content").H(el.Dp(0)).Grow().ScrollY().Px(16).Gap(12).Child(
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
			}).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx),
			el.Text(s.err).TextSize(13),
		),
		el.Div().NoShrink().P(16).Row().Justify(el.End).Gap(10).Child(
			kit.Button("Back to Settings", func() { s.keyboard = false }).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx),
			kit.Button("Save", s.save).Appearance(quietButtonAppearance).Render(cx),
		),
	)
}
