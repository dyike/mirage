package ui

import (
	"fmt"
	"math"
	"slices"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/connection"
)

func (s *settings) activeKeyboardProfile() string {
	if s.keyboardProfile == "ssh" {
		return "ssh"
	}
	return "desktop"
}

func (s *settings) activeKeyboardLayer() string {
	if s.keyboardLayer == "" {
		return "main"
	}
	return s.keyboardLayer
}

func (s *settings) currentLayerKeys() []string {
	return keyboardLayerFor(s.prefs, s.activeKeyboardProfile(), s.activeKeyboardLayer())
}

func (s *settings) setKeyboardLayout(keys []string) {
	layer := s.activeKeyboardLayer()
	if layer != "main" {
		if s.prefs.KeyboardLayers == nil {
			s.prefs.KeyboardLayers = map[string][]string{}
		}
		s.prefs.KeyboardLayers[layer] = slices.Clone(keys)
		return
	}
	if s.activeKeyboardProfile() == "ssh" {
		if !s.prefs.SSHKeyboardCustom && s.prefs.KeyboardCustom && s.prefs.KeyboardLayoutVersion < 2 {
			// Split off from legacy v1 shared layout without losing desktop keys.
			s.prefs.KeyboardKeys = keyboardLayout(s.prefs)
		}
		s.prefs.SSHKeyboardCustom = true
		s.prefs.KeyboardLayoutVersion = 2
		s.prefs.SSHKeyboardKeys = slices.Clone(keys)
		return
	}
	s.prefs.KeyboardCustom = true
	if s.prefs.KeyboardLayoutVersion == 0 || s.prefs.SSHKeyboardCustom {
		s.prefs.KeyboardLayoutVersion = 2
	}
	s.prefs.KeyboardKeys = slices.Clone(keys)
}

func (s *settings) resetCurrentKeyboardLayer() {
	layer := s.activeKeyboardLayer()
	if layer != "main" {
		delete(s.prefs.KeyboardLayers, layer)
		return
	}
	if s.activeKeyboardProfile() == "ssh" {
		s.prefs.SSHKeyboardCustom = false
		s.prefs.SSHKeyboardKeys = nil
		s.prefs.KeyboardLayoutVersion = 2
		return
	}
	if s.prefs.KeyboardCustom && s.prefs.KeyboardLayoutVersion < 2 && !s.prefs.SSHKeyboardCustom {
		s.prefs.SSHKeyboardCustom = true
		s.prefs.SSHKeyboardKeys = keyboardLayout(s.prefs)
	}
	s.prefs.KeyboardCustom = false
	s.prefs.KeyboardKeys = nil
	s.prefs.KeyboardLayoutVersion = 2
}

func isDockChromeID(id string) bool {
	return id == "extensions" || id == "collapse" || id == "keyboard"
}

func (s *settings) insertKeyboardKey(id string) {
	current := s.currentLayerKeys()
	if slices.Contains(current, id) {
		s.keyboardSelected = id
		return
	}
	if s.activeKeyboardLayer() == "main" && !isDockChromeID(id) {
		// Insert ordinary keys before trailing dock controls so right-pinned
		// controls stay anchored at the end of the bar.
		at := len(current)
		for at > 0 && isDockChromeID(current[at-1]) {
			at--
		}
		current = slices.Insert(current, at, id)
	} else {
		current = append(current, id)
	}
	s.keyboardSelected = id
	s.keyboardReveal = true
	s.setKeyboardLayout(current)
}

func (s *settings) removeKeyboardKey(id string) {
	if s.activeKeyboardLayer() == "main" && id == "collapse" {
		return
	}
	current := s.currentLayerKeys()
	n := slices.Index(current, id)
	if n < 0 {
		return
	}
	next := slices.Delete(current, n, n+1)
	if s.keyboardSelected == id {
		if len(next) == 0 {
			s.keyboardSelected = ""
		} else if n < len(next) {
			s.keyboardSelected = next[n]
		} else {
			s.keyboardSelected = next[len(next)-1]
		}
	}
	s.setKeyboardLayout(next)
}

func (s *settings) moveKeyboardKey(id string, delta int) {
	keys := s.currentLayerKeys()
	i := slices.Index(keys, id)
	j := i + delta
	if i < 0 || j < 0 || j >= len(keys) {
		return
	}
	keys[i], keys[j] = keys[j], keys[i]
	s.keyboardSelected = id
	s.keyboardReveal = true
	s.setKeyboardLayout(keys)
}

func (s *settings) ensureSelectedKey(keys []string) string {
	if s.keyboardSelected != "" && slices.Contains(keys, s.keyboardSelected) {
		return s.keyboardSelected
	}
	for _, id := range keys {
		if id != "collapse" {
			s.keyboardSelected = id
			return id
		}
	}
	if len(keys) > 0 {
		s.keyboardSelected = keys[0]
		return keys[0]
	}
	s.keyboardSelected = ""
	return ""
}

func (s *settings) renderKeycapBadge(cx *el.Context, item keyboardItem, proto string, active bool) el.Element {
	face, glyph := keyboardItemCap(item, proto)
	bg, fg := colChromeKey, colOnChrome
	if active {
		bg, fg = colAccent, theme.RGB(0xFFFFFF)
	}
	var capContent el.Element
	if glyph != "" {
		capContent = icon(cx, glyph, 13, fg)
	} else {
		size := float32(11)
		if len([]rune(face)) >= 4 {
			size = 9.5
		}
		capContent = el.Text(face).TextSize(size).Medium().TextColor(fg).MaxLines(1)
	}
	return el.Div().MinW(el.Dp(26)).H(el.Dp(24)).Px(5).NoShrink().Rounded(5).
		Bg(bg).TextColor(fg).Center().Child(capContent)
}

func (s *settings) keyboardPage(cx *el.Context) el.Element {
	width, height := cx.ViewportSize()
	compact := width < 600 || height < 500
	w, h, radius := min(780, width-32), min(900, height-32), float32(16)
	if compact {
		w, h, radius = width, height, 0
	}
	contentW := max(float32(240), w-32)
	textScale := max(float32(1), cx.TextScale())

	controlHeight := float32(44)
	chipBaseHeight := float32(44)
	removeSize := float32(36)
	spacing := float32(12)
	headerPy, footerPy := float32(12), float32(12)
	if compact {
		controlHeight = 36
		chipBaseHeight = 40
		removeSize = 32
		spacing = 8
		headerPy, footerPy = 8, 8
	}

	layer := s.activeKeyboardLayer()
	profile := s.activeKeyboardProfile()
	keys := s.currentLayerKeys()
	// Show the real dock order for main row (collapse is always present before keyboard).
	editableKeys := keys
	selectedID := s.ensureSelectedKey(editableKeys)
	selectedIdx := slices.Index(editableKeys, selectedID)

	proto := connection.ProtocolMac
	if profile == "ssh" {
		proto = connection.ProtocolSSH
	} else if s.a.sess != nil && s.a.sess.conn.Proto != connection.ProtocolSSH && s.a.sess.conn.Proto != "" {
		proto = s.a.sess.conn.Proto
	}

	// 1. Header with quick Restore button.
	header := el.Div().Name("Keyboard layout header").NoShrink().Px(16).Py(headerPy).Row().Items(el.Center).Gap(8).Child(
		el.Text("Keyboard Layout").TextSize(19).Bold().Grow(),
		control().ID("reset-keyboard-layer").Name("Restore default layout").H(el.Dp(max(32, controlHeight-6))).Px(10).Rounded(8).
			Bg(colField).Center().CursorPointer().OnClick(s.resetCurrentKeyboardLayer).
			Child(el.Text("Reset row").TextSize(12).Medium()),
	)
	if s.a.desktop {
		header.Child(control().ID("close-keyboard-settings").Name("Close settings").Size(el.Dp(32)).Rounded(8).Center().CursorPointer().
			OnClick(s.a.closeSettings).Child(icon(cx, "close", 18, colInk)))
	}

	// 2. Layer chooser: responsive grid so every tab stays inside the panel & fits large text.
	layerCols := max(2, min(6, int(contentW/(96*textScale))))
	if !compact && layerCols > 3 && contentW < 640 {
		layerCols = 3
	}
	chooser := el.Div().Grid(layerCols).Gap(6)
	for _, choice := range keyboardLayerChoices {
		cid := choice.id
		selected := layer == cid
		btn := choiceControl(selected, false).Name("Edit keyboard layer " + cid).MinH(el.Dp(controlHeight)).Py(5).Px(8).
			Rounded(8).Center().CursorPointer().OnClick(func() {
			s.keyboardLayer = cid
			s.keyboardSelected = ""
		}).Child(el.Text(keyboardLayerTitle(cid)).TextSize(13).Medium().MaxLines(1))
		chooser.Child(btn)
	}

	// 3. Profile switcher (Desktop vs SSH) + One-Tap Presets when editing Main row.
	var profileAndPresets el.Element
	if layer == "main" {
		profileRow := el.Div().Row().Items(el.Center).Gap(6)
		for _, p := range []struct{ id, label string }{{"desktop", "Remote Desktop"}, {"ssh", "SSH Terminal"}} {
			pid := p.id
			on := profile == pid
			custom := (pid == "desktop" && s.prefs.KeyboardCustom) || (pid == "ssh" && (s.prefs.SSHKeyboardCustom || (s.prefs.KeyboardCustom && s.prefs.KeyboardLayoutVersion < 2)))
			caption := p.label
			if custom {
				caption += " •"
			}
			profileRow.Child(choiceControl(on, false).ID("kbd-profile-" + pid).Name("Keyboard profile " + pid).
				H(el.Dp(max(32, controlHeight-6))).Px(10).Grow().Rounded(8).Center().CursorPointer().
				OnClick(func() {
					s.keyboardProfile = pid
					s.keyboardSelected = ""
				}).Child(el.Text(caption).TextSize(12).Medium().MaxLines(1)))
		}

		presetList := keyboardPresetsFor(profile)
		presetRow := el.Div().Row().Items(el.Center).Gap(6)
		presetRow.Child(el.Text("Presets").TextSize(12).TextColor(colMuted).NoShrink().Mr(2))
		for _, pr := range presetList {
			pr := pr
			active := slices.Equal(editableKeys, pr.keys)
			presetRow.Child(choiceControl(active, false).ID("kbd-preset-" + pr.id).Name("Preset " + pr.label).
				H(el.Dp(30)).Px(10).NoShrink().Rounded(7).Center().CursorPointer().
				OnClick(func() {
					if pr.id == "desktop-standard" || pr.id == "ssh-standard" {
						s.resetCurrentKeyboardLayer()
					} else {
						s.setKeyboardLayout(pr.keys)
					}
					s.keyboardSelected = ""
				}).Child(el.Text(pr.label).TextSize(12).MaxLines(1)))
		}
		presetScroll := el.Div().W(el.Dp(0)).Grow().ScrollX().Scrollbars(el.ScrollbarHidden).Child(presetRow)

		if contentW >= 540 {
			// Single compact horizontal bar on landscape phone & tablet!
			profileRow.NoShrink()
			profileAndPresets = el.Div().Row().Items(el.Center).Gap(12).Child(profileRow, presetScroll)
		} else {
			profileAndPresets = el.Div().Gap(6).Child(profileRow, el.Div().Row().Items(el.Center).Child(presetScroll))
		}
	}

	// 4. Interactive Live Dark Preview Stage + Selected Key Inspector.
	if s.previewDock == nil {
		s.previewDock = &sessionView{a: s.a, screen: &screen{}}
	}
	s.previewDock.a = s.a
	s.previewDock.conn = connection.Profile{Proto: proto}
	if proto == connection.ProtocolSSH {
		if s.previewDock.terminalView == nil {
			s.previewDock.terminalView = &terminalView{}
		}
	} else {
		s.previewDock.terminalView = nil
	}

	previewStrip := el.Div().Name("Keyboard layout preview").NoShrink().
		Child(s.previewDock.keyboardRowInteractive(cx, s.prefs, layer, contentW, height, true, selectedID, func(id string) {
			if slices.Contains(editableKeys, id) {
				s.keyboardSelected = id
				s.keyboardReveal = true
			}
		}))
	if s.keyboardReveal && selectedIdx >= 0 {
		s.keyboardReveal = false
		split := len(editableKeys)
		if layer == "main" {
			for split > 0 && isDockChromeID(editableKeys[split-1]) {
				split--
			}
		}
		if selectedIdx < split {
			pKeyW, pGap, pSide := float32(dockKeyWidth), float32(4), float32(4)
			if contentW < 600 {
				pGap, pSide = 6, 3
				pKeyW = float32(math.Floor(float64((contentW - 2*pSide - 9*pGap) / 10)))
			} else if height > 0 && height < 420 {
				pKeyW = 36
			}
			left := float32(selectedIdx) * (pKeyW + pGap)
			cx.ScrollIntoViewX("preview-strip-"+layer, max(0, left-8), left+pKeyW+8)
		}
	}

	inspector := el.Div().Row().Items(el.Center).Px(10).Py(6).Gap(6).Bg(theme.RGB(0x23252A)).TextColor(colOnChrome)
	if selectedIdx >= 0 && selectedID != "" {
		selItem, _ := keyboardItemByID(selectedID)
		canLeft := selectedIdx > 0
		canRight := selectedIdx < len(editableKeys)-1
		canRemove := !(layer == "main" && selectedID == "collapse")

		inspector.Child(
			s.renderKeycapBadge(cx, selItem, proto, true),
			el.Text(fmt.Sprintf("%s · %d/%d", keyboardItemTitle(selItem), selectedIdx+1, len(editableKeys))).
				TextSize(12).Medium().MaxLines(1).Grow(),
		)

		actionBtn := func(id, name, label, ic string, enabled bool, fn func()) el.Element {
			bg, fg := colChromeKey, colOnChrome
			if !enabled {
				fg = theme.RGB(0x666A73)
			}
			var inner el.Element
			if ic != "" {
				inner = icon(cx, ic, 15, fg)
			} else {
				inner = el.Text(label).TextSize(12).Medium()
			}
			b := control().ID(id).Name(name).H(el.Dp(30)).MinW(el.Dp(34)).Px(8).NoShrink().Rounded(6).
				Bg(bg).TextColor(fg).Center()
			if enabled {
				b.CursorPointer().OnClick(fn)
			} else {
				b.Disabled(true)
			}
			return b.Child(inner)
		}

		inspector.Child(
			actionBtn("move-key-left", "Move key left", "", "hide-toolbar-left", canLeft, func() { s.moveKeyboardKey(selectedID, -1) }),
			actionBtn("move-key-right", "Move key right", "", "hide-toolbar-right", canRight, func() { s.moveKeyboardKey(selectedID, 1) }),
		)
		if canRemove {
			inspector.Child(actionBtn("remove-selected-key", "Remove selected key", "Remove", "", true, func() { s.removeKeyboardKey(selectedID) }))
		} else {
			inspector.Child(el.Text("Pinned").TextSize(11).TextColor(colChromeDim).Px(6))
		}
	} else {
		inspector.Child(el.Text("This layer has no keys yet. Tap keys below to add them.").TextSize(12).TextColor(colChromeDim).Py(4))
	}

	stage := el.Div().NoShrink().Rounded(10).Bg(colChrome).Border(1, colLine).Child(
		previewStrip,
		el.Div().H(el.Dp(1)).Mx(8).Bg(theme.RGB(0x2F3239)),
		inspector.Rounded(10),
	)

	// 5. Compact Keycap Arrangement Grid (tap to select, drag to reorder, × to remove).
	itemWidth := float32(156)
	if compact {
		itemWidth = 142
	}
	columns := max(1, int(contentW/(itemWidth*textScale)))
	cellHeight := float32(math.Ceil(float64(max(chipBaseHeight, 38*textScale))))
	cellWidth := (contentW - float32(columns-1)*6) / float32(columns)

	// Only capture horizontal-dominant drags on the grid so vertical touch
	// swipes anywhere over the key cards scroll the page effortlessly.
	list := el.Div().ID("keyboard-arrangement-grid").Name("Keyboard arrangement grid").Grid(columns).Gap(6).
		DragAccept(func(dx, dy float32) bool {
			return math.Abs(float64(dx)) > math.Abs(float64(dy))*1.2
		}).OnDrag(func(ev el.DragEvent) {
		col, row := int(ev.X/(cellWidth+6)), int(ev.Y/(cellHeight+6))
		target := row*columns + col
		switch ev.Kind {
		case el.DragStart:
			s.keyboardDragging = ev.X >= 0 && ev.Y >= 0 && target >= 0 && target < len(editableKeys)
			s.keyboardDrag, s.keyboardTarget = target, target
			if s.keyboardDragging {
				s.keyboardSelected = editableKeys[target]
				s.keyboardReveal = true
			}
		case el.DragMove:
			if s.keyboardDragging {
				s.keyboardTarget = max(0, min(len(editableKeys)-1, target))
			}
		case el.DragEnd:
			if s.keyboardDragging && !ev.Canceled {
				from, to := s.keyboardDrag, max(0, min(len(editableKeys)-1, target))
				current := s.currentLayerKeys()
				if from < len(current) && to < len(current) && from != to {
					id := current[from]
					current = slices.Delete(current, from, from+1)
					current = slices.Insert(current, to, id)
					s.keyboardSelected = id
					s.keyboardReveal = true
					s.setKeyboardLayout(current)
				}
			}
			s.keyboardDragging = false
		}
	})

	for i, id := range editableKeys {
		id := id
		item, _ := keyboardItemByID(id)
		isSelected := id == selectedID
		isDragging := s.keyboardDragging && (i == s.keyboardDrag || i == s.keyboardTarget)

		cell := el.Div().ID("layout-" + id).Name("Layout key " + id).H(el.Dp(cellHeight)).Rounded(8).
			Bg(colSurface).Row().Items(el.Center).Pl(6).Pr(2).Gap(6)
		if isDragging {
			cell.Bg(colField).Border(2, colAccent)
		} else if isSelected {
			cell.Border(1.5, colAccent)
		} else {
			cell.Border(1, colLine)
		}

		selectArea := el.Div().H(el.Dp(cellHeight)).Grow().Row().Items(el.Center).Gap(6).Child(
			icon(cx, "grip", 12, colMuted),
			s.renderKeycapBadge(cx, item, proto, isSelected),
			el.Text(keyboardItemTitle(item)).TextSize(12.5).MaxLines(1).Grow(),
		)
		cell.CursorPointer().Child(selectArea)

		if layer == "main" && id == "collapse" {
			cell.Child(el.Text("Pin").TextSize(11).TextColor(colMuted).Px(6).NoShrink())
		} else {
			cell.Child(control().Name("Remove " + id).Size(el.Dp(removeSize)).NoShrink().Rounded(6).Center().CursorPointer().
				OnClick(func() { s.removeKeyboardKey(id) }).Child(icon(cx, "close", 12, colMuted)))
		}
		list.Child(cell)
	}
	if len(editableKeys) == 0 {
		list.Child(el.Text("Empty row — tap any key below to add it.").TextSize(13).TextColor(colMuted).Py(4))
	}

	// 6. Categorized Add-Keys Drawer.
	activeCat := s.keyboardAddCat
	if activeCat == "" {
		activeCat = "common"
	}
	catCols := max(2, min(4, int(contentW/(82*textScale))))
	catTabs := el.Div().Grid(catCols).Gap(6)
	for _, cat := range keyboardAddCategories {
		cid := cat.id
		on := activeCat == cid
		catTabs.Child(choiceControl(on, false).ID("add-cat-" + cid).Name("Key category " + cat.label).
			MinH(el.Dp(max(34, controlHeight-6))).Py(4).Px(8).Rounded(8).Center().CursorPointer().
			OnClick(func() { s.keyboardAddCat = cid }).
			Child(el.Text(cat.label).TextSize(12.5).Medium().MaxLines(1)))
	}

	var batchBar el.Element
	if activeCat == "symbols" || activeCat == "fn" {
		batches := el.Div().Row().Items(el.Center).Gap(6).ScrollX().Scrollbars(el.ScrollbarHidden)
		addBatch := func(label string, ids []string) {
			batches.Child(kit.Button(label, func() {
				cur := s.currentLayerKeys()
				for _, id := range ids {
					if !slices.Contains(cur, id) {
						if s.activeKeyboardLayer() == "main" && !isDockChromeID(id) {
							at := len(cur)
							for at > 0 && isDockChromeID(cur[at-1]) {
								at--
							}
							cur = slices.Insert(cur, at, id)
						} else {
							cur = append(cur, id)
						}
					}
				}
				s.setKeyboardLayout(cur)
			}).Size(max(32, controlHeight-6)).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx))
		}
		if activeCat == "symbols" {
			addBatch("Add 0–9", defaultKeyboardLayer("numbers"))
			addBatch("Add symbols", defaultKeyboardLayer("symbols"))
		} else {
			addBatch("Add F1–F12", defaultKeyboardLayer("fn"))
		}
		batchBar = batches
	}

	availCols := max(2, min(4, int(contentW/(136*textScale))))
	if activeCat == "symbols" {
		availCols = max(3, min(6, int(contentW/(76*textScale))))
	}
	available := el.Div().Grid(availCols).Gap(6)
	for _, item := range keyboardItemsForCategory(activeCat) {
		item := item
		present := slices.Contains(editableKeys, item.id)
		if activeCat == "symbols" {
			// Compact square-ish keycap tiles for digits and punctuation!
			face, _ := keyboardItemCap(item, proto)
			bg, fg := colSurface, colInk
			prefix := "+ "
			name := "Add " + item.id
			if present {
				bg, fg = colField, colMuted
				prefix = "✓ "
				name = "Added " + item.id
			}
			tile := control().Name(name).MinH(el.Dp(controlHeight)).Px(6).Rounded(8).Bg(bg).TextColor(fg).
				Border(1, colLine).Center().CursorPointer().OnClick(func() {
				if present {
					s.removeKeyboardKey(item.id)
				} else {
					s.insertKeyboardKey(item.id)
				}
			}).Child(el.Text(prefix + face).TextSize(13).Medium().MaxLines(1))
			available.Child(tile)
			continue
		}

		bg, fg := colSurface, colInk
		actionBadge := "+"
		name := "Add " + item.id
		if present {
			bg, fg = colField, colMuted
			actionBadge = "✓"
			name = "Added " + item.id
		}
		tile := control().Name(name).MinH(el.Dp(controlHeight)).Py(5).Px(8).Rounded(8).Bg(bg).TextColor(fg).
			Border(1, colLine).Row().Items(el.Center).Gap(6).CursorPointer().OnClick(func() {
			if present {
				s.removeKeyboardKey(item.id)
			} else {
				s.insertKeyboardKey(item.id)
			}
		}).Child(
			s.renderKeycapBadge(cx, item, proto, false),
			el.Text(keyboardItemTitle(item)).TextSize(12.5).MaxLines(1).Grow(),
			el.Text(actionBadge).TextSize(13).Medium().TextColor(colMuted).NoShrink(),
		)
		available.Child(tile)
	}

	sectionHeader := func(title, hint string) el.Element {
		row := el.Div().Row().Items(el.Center).Gap(8).Child(el.Text(title).TextSize(13.5).Medium().Grow())
		if hint != "" && !compact {
			row.Child(el.Text(hint).TextSize(12).TextColor(colMuted))
		}
		return row
	}

	bodyChildren := []el.Element{chooser}
	if profileAndPresets != nil {
		bodyChildren = append(bodyChildren, profileAndPresets)
	}
	bodyChildren = append(bodyChildren,
		stage,
		sectionHeader(fmt.Sprintf("Keys in %s (%d)", keyboardLayerTitle(layer), len(editableKeys)), "Tap to select · ←/→ or drag to reorder"),
		list,
		sectionHeader("Add keys", "Tap to toggle keys in this row"),
		catTabs,
	)
	if batchBar != nil {
		bodyChildren = append(bodyChildren, batchBar)
	}
	bodyChildren = append(bodyChildren, available)
	if s.err != "" {
		bodyChildren = append(bodyChildren, el.Text(s.err).TextSize(13).TextColor(colStatusInk))
	}

	return el.Div().Name("Keyboard layout settings").W(el.Dp(w)).H(el.Dp(h)).Rounded(radius).Bg(colGround).TextColor(colInk).Child(
		header,
		el.Div().ID("keyboard-layout-scroll").Name("Keyboard layout content").H(el.Dp(0)).Grow().ScrollY().Px(16).Pb(12).Gap(spacing).Child(bodyChildren...),
		el.Div().H(el.Dp(1)).NoShrink().Bg(colDivider),
		el.Div().NoShrink().Px(16).Py(footerPy).Row().Justify(el.End).Gap(10).Child(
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
	case "primary-modifier":
		return "Cmd / Alt"
	case "alt":
		return "Option / Alt"
	case "command":
		return "Cmd / Super"
	case "left":
		return "Left"
	case "right":
		return "Right"
	case "up":
		return "Up"
	case "down":
		return "Down"
	case "page-up":
		return "Page Up"
	case "page-down":
		return "Page Down"
	case "extensions":
		return "Extra keys"
	case "collapse":
		return "Hide key bar"
	case "keyboard":
		return "Keyboard"
	case "pin":
		return "Pin bar"
	}
	return item.label
}
