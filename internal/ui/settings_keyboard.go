package ui

import (
	"fmt"
	"image/color"
	"math"
	"slices"

	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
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

func (s *settings) isCurrentLayerCustomized() bool {
	layer := s.activeKeyboardLayer()
	if layer != "main" {
		_, ok := s.prefs.KeyboardLayers[layer]
		return ok
	}
	if s.activeKeyboardProfile() == "ssh" {
		return s.prefs.SSHKeyboardCustom || (s.prefs.KeyboardCustom && s.prefs.KeyboardLayoutVersion < 2)
	}
	return s.prefs.KeyboardCustom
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

// observeEdgeSwipeBack listens passively along the left edge (28dp) for a
// rightward swipe so mobile users can swipe back to Settings naturally
// without blocking buttons or scrolling inside the page.
func (s *settings) observeEdgeSwipeBack(gtx core.C, onBack func()) {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &s.swipeBackTag)
	edgePx := float32(gtx.Dp(28))
	triggerPx := float32(gtx.Dp(56))
	cancelYPx := float32(gtx.Dp(28))
	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target: &s.swipeBackTag,
			Kinds:  pointer.Press | pointer.Drag | pointer.Move | pointer.Release | pointer.Cancel,
		})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok || pe.Source != pointer.Touch {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			if pe.Position.X <= edgePx {
				s.swipeBackActive = true
				s.swipeBackID = pe.PointerID
				s.swipeBackStart = pe.Position
			} else {
				s.swipeBackActive = false
			}
		case pointer.Drag, pointer.Move:
			if !s.swipeBackActive || pe.PointerID != s.swipeBackID {
				continue
			}
			dx := pe.Position.X - s.swipeBackStart.X
			dy := pe.Position.Y - s.swipeBackStart.Y
			if math.Abs(float64(dy)) > float64(cancelYPx) && math.Abs(float64(dy)) >= float64(dx) {
				s.swipeBackActive = false
				continue
			}
			if dx >= triggerPx && float64(dx) > math.Abs(float64(dy))*1.5 {
				s.swipeBackActive = false
				onBack()
			}
		case pointer.Release, pointer.Cancel:
			if s.swipeBackActive && (pe.Kind == pointer.Cancel || pe.PointerID == s.swipeBackID) {
				dx := pe.Position.X - s.swipeBackStart.X
				dy := pe.Position.Y - s.swipeBackStart.Y
				s.swipeBackActive = false
				if pe.Kind == pointer.Release && dx >= triggerPx && float64(dx) > math.Abs(float64(dy))*1.5 {
					onBack()
				}
			}
		}
	}
}

func segmentedTab(selected bool) *el.DivEl {
	btn := control().Selected(selected).CursorPointer()
	if selected {
		btn.Bg(colSurface).TextColor(colInk).Border(1, colLine)
	} else {
		btn.TextColor(colMuted).Border(1, color.NRGBA{})
	}
	return btn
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
	headerPy, footerPy := float32(14), float32(12)
	cardPad, cardGap := float32(10), float32(8)
	if compact {
		controlHeight = 36
		chipBaseHeight = 40
		removeSize = 32
		spacing = 8
		headerPy, footerPy = 8, 8
		cardPad, cardGap = 8, 6
	}

	layer := s.activeKeyboardLayer()
	profile := s.activeKeyboardProfile()
	editableKeys := s.currentLayerKeys()
	selectedID := s.ensureSelectedKey(editableKeys)
	selectedIdx := slices.Index(editableKeys, selectedID)

	proto := connection.ProtocolMac
	if profile == "ssh" {
		proto = connection.ProtocolSSH
	} else if s.a.sess != nil && s.a.sess.conn.Proto != connection.ProtocolSSH && s.a.sess.conn.Proto != "" {
		proto = s.a.sess.conn.Proto
	}

	// 1. Standard Mirage Header (title only, plus Close × on desktop).
	header := el.Div().Name("Keyboard layout header").NoShrink().Px(16).Py(headerPy).Row().Items(el.Center).Child(
		el.Text("Keyboard Layout").TextSize(20).Bold().Grow(),
	)
	if s.a.desktop {
		header.Child(control().ID("close-keyboard-settings").Name("Close settings").Size(el.Dp(32)).Rounded(8).Center().CursorPointer().
			OnClick(s.a.closeSettings).Child(icon(cx, "close", 18, colInk)))
	}

	// 2. Level 1 Hierarchy: Desktop vs SSH + Profile Preset Mode (always visible so
	// switching between Main row and other layers never shifts the layout vertically).
	profileSwitch := el.Div().Row().Items(el.Center).Gap(4).P(3).Rounded(10).Bg(colViewTrack)
	for _, p := range []struct{ id, label, iconName string }{
		{"desktop", "Desktop", "monitor"},
		{"ssh", "SSH", "terminal"},
	} {
		pid := p.id
		on := profile == pid
		fg := colMuted
		if on {
			fg = colInk
		}
		profileSwitch.Child(segmentedTab(on).ID("kbd-profile-" + pid).Name("Keyboard profile " + pid).
			H(el.Dp(max(32, controlHeight-6))).Px(14).Grow().Rounded(8).Row().Items(el.Center).Justify(el.Center).Gap(6).
			OnClick(func() {
				s.keyboardProfile = pid
				s.keyboardSelected = ""
			}).Child(
			icon(cx, p.iconName, 15, fg),
			el.Text(p.label).TextSize(13.5).Medium().MaxLines(1),
		))
	}

	mainKeys := keyboardLayerFor(s.prefs, profile, "main")
	presetRow := el.Div().H(el.Dp(30)).Row().Items(el.Center).Gap(6)
	presetRow.Child(el.Text("Preset").TextSize(12.5).Medium().TextColor(colMuted).NoShrink().Mr(2))
	for _, pr := range keyboardPresetsFor(profile) {
		pr := pr
		active := slices.Equal(mainKeys, pr.keys)
		pill := control().ID("kbd-preset-" + pr.id).Name("Preset " + pr.label).Selected(active).
			H(el.Dp(28)).Px(10).NoShrink().Rounded(7).Center().CursorPointer().
			OnClick(func() {
				s.keyboardLayer = "main"
				if pr.id == "desktop-standard" || pr.id == "ssh-standard" {
					s.resetCurrentKeyboardLayer()
				} else {
					s.setKeyboardLayout(pr.keys)
				}
				s.keyboardSelected = ""
			})
		if active {
			pill.Bg(colAccent).TextColor(theme.RGB(0xFFFFFF))
		} else {
			pill.Bg(colViewTrack).TextColor(colInk)
		}
		presetRow.Child(pill.Child(el.Text(pr.label).TextSize(12).Medium().MaxLines(1)))
	}
	presetBar := el.Div().ID("kbd-preset-scroll").H(el.Dp(30)).W(el.Dp(0)).Grow().ScrollX().Scrollbars(el.ScrollbarHidden).Child(presetRow)

	var topCategoryBar el.Element
	if contentW >= 540 {
		// Landscape phone & tablet: Desktop/SSH and Presets sit side-by-side in one fixed-height bar.
		profileSwitch.NoShrink()
		topCategoryBar = el.Div().NoShrink().Row().Items(el.Center).Gap(12).Child(profileSwitch, presetBar)
	} else {
		topCategoryBar = el.Div().NoShrink().Gap(cardGap).Child(
			profileSwitch,
			el.Div().H(el.Dp(30)).Row().Items(el.Center).Child(presetBar),
		)
	}

	// 3. Level 2 Hierarchy: Row/Layer selector + Live Preview Card (constant height).
	cardInnerW := max(float32(220), contentW-2*cardPad)

	layerCols := max(2, min(6, int(cardInnerW/(94*textScale))))
	if !compact && layerCols > 3 && cardInnerW < 620 {
		layerCols = 3
	}
	layerTrack := el.Div().Grid(layerCols).Gap(4).P(3).Rounded(9).Bg(colViewTrack)
	for _, choice := range keyboardLayerChoices {
		cid := choice.id
		selected := layer == cid
		btn := segmentedTab(selected).Name("Edit keyboard layer " + cid).MinH(el.Dp(controlHeight)).Py(4).Px(6).
			Rounded(7).Center().OnClick(func() {
			s.keyboardLayer = cid
			s.keyboardSelected = ""
		}).Child(el.Text(keyboardLayerTitle(cid)).TextSize(12.5).Medium().MaxLines(1))
		layerTrack.Child(btn)
	}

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
		Child(s.previewDock.keyboardRowInteractive(cx, s.prefs, layer, cardInnerW, height, true, selectedID, func(id string) {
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
			if cardInnerW < 600 {
				pGap, pSide = 6, 3
				pKeyW = float32(math.Floor(float64((cardInnerW - 2*pSide - 9*pGap) / 10)))
			} else if height > 0 && height < 420 {
				pKeyW = 36
			}
			left := float32(selectedIdx) * (pKeyW + pGap)
			cx.ScrollIntoViewX("preview-strip-"+layer, max(0, left-8), left+pKeyW+8)
		}
	}

	inspector := el.Div().H(el.Dp(42)).Row().Items(el.Center).Px(10).Gap(6).Bg(theme.RGB(0x23252A)).TextColor(colOnChrome)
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
		inspector.Child(el.Text("Empty row — add keys below.").TextSize(12).TextColor(colChromeDim))
	}

	stage := el.Div().NoShrink().Rounded(9).Bg(colChrome).Child(
		previewStrip,
		el.Div().H(el.Dp(1)).Mx(8).Bg(theme.RGB(0x2F3239)),
		inspector.Rounded(9),
	)

	dockCard := el.Div().NoShrink().P(cardPad).Gap(cardGap).Rounded(12).Bg(colSurface).Border(1, colLine).Child(layerTrack, stage)

	// 4. Current Row Keys Grid + fixed-height header so Restore Default never shifts cards.
	keysHeader := el.Div().H(el.Dp(26)).NoShrink().Row().Items(el.Center).Px(4).Gap(8).Child(
		el.Text(fmt.Sprintf("%s (%d)", keyboardLayerTitle(layer), len(editableKeys))).TextSize(13).Medium().TextColor(colMuted).Grow(),
	)
	if s.isCurrentLayerCustomized() {
		keysHeader.Child(
			control().ID("reset-keyboard-layer").Name("Restore default layout").H(el.Dp(26)).Px(8).Rounded(6).
				Center().CursorPointer().OnClick(s.resetCurrentKeyboardLayer).
				Child(el.Text("Restore default").TextSize(12).Medium().TextColor(colAccent)),
		)
	} else if !compact {
		keysHeader.Child(el.Text("Tap to select · ←/→ or drag horizontally").TextSize(12).TextColor(colMuted))
	}

	itemWidth := float32(156)
	if compact {
		itemWidth = 142
	}
	columns := max(1, int(contentW/(itemWidth*textScale)))
	cellHeight := float32(math.Ceil(float64(max(chipBaseHeight, 38*textScale))))
	cellWidth := (contentW - float32(columns-1)*6) / float32(columns)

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
		list.Child(el.Text("Empty row — add keys below.").TextSize(13).TextColor(colMuted).Py(4))
	}

	// 5. Clean Add Keys Card (ONLY shows keys not already in this row — zero duplicate clutter!).
	activeCat := s.keyboardAddCat
	if activeCat == "" {
		activeCat = "common"
	}
	catCols := max(2, min(4, int(cardInnerW/(78*textScale))))
	catTabs := el.Div().Grid(catCols).Gap(4).P(3).Rounded(9).Bg(colViewTrack)
	for _, cat := range keyboardAddCategories {
		cid := cat.id
		on := activeCat == cid
		catTabs.Child(segmentedTab(on).ID("add-cat-" + cid).Name("Key category " + cat.label).
			MinH(el.Dp(max(32, controlHeight-6))).Py(4).Px(6).Rounded(7).Center().
			OnClick(func() { s.keyboardAddCat = cid }).
			Child(el.Text(cat.label).TextSize(12).Medium().MaxLines(1)))
	}

	addHeader := el.Div().H(el.Dp(26)).NoShrink().Row().Items(el.Center).Px(4).Gap(6).Child(
		el.Text("Add keys").TextSize(13).Medium().TextColor(colMuted).Grow(),
	)
	if activeCat == "symbols" || activeCat == "fn" {
		addBatch := func(id, label string, ids []string) {
			missing := false
			for _, keyID := range ids {
				if !slices.Contains(editableKeys, keyID) {
					missing = true
					break
				}
			}
			if !missing {
				return
			}
			addHeader.Child(control().ID(id).Name(label).H(el.Dp(26)).Px(8).Rounded(6).
				Center().CursorPointer().OnClick(func() {
				cur := s.currentLayerKeys()
				for _, keyID := range ids {
					if !slices.Contains(cur, keyID) {
						if s.activeKeyboardLayer() == "main" && !isDockChromeID(keyID) {
							at := len(cur)
							for at > 0 && isDockChromeID(cur[at-1]) {
								at--
							}
							cur = slices.Insert(cur, at, keyID)
						} else {
							cur = append(cur, keyID)
						}
					}
				}
				s.setKeyboardLayout(cur)
			}).Child(el.Text("+ " + label).TextSize(12).Medium().TextColor(colAccent)))
		}
		if activeCat == "symbols" {
			addBatch("batch-add-digits", "Add 0–9", defaultKeyboardLayer("numbers"))
			addBatch("batch-add-symbols", "Add symbols", defaultKeyboardLayer("symbols"))
		} else {
			addBatch("batch-add-fn", "Add F1–F12", defaultKeyboardLayer("fn"))
		}
	}

	addCardChildren := []el.Element{catTabs}

	availCols := max(2, min(4, int(cardInnerW/(132*textScale))))
	if activeCat == "symbols" {
		availCols = max(3, min(6, int(cardInnerW/(72*textScale))))
	}
	available := el.Div().Grid(availCols).Gap(6)
	unaddedCount := 0
	for _, item := range keyboardItemsForCategory(activeCat) {
		if slices.Contains(editableKeys, item.id) {
			continue
		}
		unaddedCount++
		item := item
		if activeCat == "symbols" {
			face, _ := keyboardItemCap(item, proto)
			tile := control().Name("Add " + item.id).MinH(el.Dp(controlHeight)).Px(6).Rounded(8).Bg(colGround).TextColor(colInk).
				Border(1, colLine).Center().CursorPointer().OnClick(func() { s.insertKeyboardKey(item.id) }).
				Child(el.Text("+ " + face).TextSize(13).Medium().MaxLines(1))
			available.Child(tile)
			continue
		}

		tile := control().Name("Add " + item.id).MinH(el.Dp(controlHeight)).Py(5).Px(8).Rounded(8).Bg(colGround).TextColor(colInk).
			Border(1, colLine).Row().Items(el.Center).Gap(6).CursorPointer().OnClick(func() { s.insertKeyboardKey(item.id) }).
			Child(
				s.renderKeycapBadge(cx, item, proto, false),
				el.Text(keyboardItemTitle(item)).TextSize(12.5).MaxLines(1).Grow(),
				el.Text("+").TextSize(14).Medium().TextColor(colAccent).NoShrink(),
			)
		available.Child(tile)
	}
	if unaddedCount > 0 {
		addCardChildren = append(addCardChildren, available)
	} else {
		addCardChildren = append(addCardChildren, el.Text("All keys in this group are already in this row.").TextSize(12.5).TextColor(colMuted).Px(4).Py(6))
	}
	addCard := el.Div().NoShrink().P(cardPad).Gap(cardGap).Rounded(12).Bg(colSurface).Border(1, colLine).Child(addCardChildren...)

	bodyChildren := []el.Element{
		topCategoryBar,
		dockCard,
		keysHeader,
		list,
		addHeader,
		addCard,
	}
	if s.err != "" {
		bodyChildren = append(bodyChildren, el.Text(s.err).TextSize(13).TextColor(colStatusInk))
	}

	// 6. Standard Mirage Footer: Back to Settings + Save.
	footer := el.Div().NoShrink().Px(16).Py(footerPy).Row().Justify(el.End).Gap(10).Child(
		kit.Button("Back to Settings", func() { s.keyboard = false }).Size(controlHeight).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx),
		kit.Button("Save", s.save).Size(controlHeight).Appearance(quietButtonAppearance).Render(cx),
	)

	page := el.Div().Name("Keyboard layout settings").W(el.Dp(w)).H(el.Dp(h)).Rounded(radius).Bg(colGround).TextColor(colInk).Child(
		header,
		el.Div().ID("keyboard-layout-scroll").Name("Keyboard layout content").H(el.Dp(0)).Grow().ScrollY().Px(16).Pb(12).Gap(spacing).Child(bodyChildren...),
		el.Div().H(el.Dp(1)).NoShrink().Bg(colDivider),
		footer,
	)
	page.Decorate(func(gtx core.C, draw func()) {
		draw()
		s.observeEdgeSwipeBack(gtx, func() { s.keyboard = false })
	})
	return page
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
