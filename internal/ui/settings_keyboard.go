package ui

import (
	"fmt"
	"math"
	"slices"

	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"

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

func (s *settings) persistKeyboardNow() {
	s.persistNow()
	for _, session := range s.a.allSessions() {
		if session.terminalView != nil {
			session.terminalView.resetDockModifiers()
		}
		if session.screen != nil {
			session.screen.releaseLatched()
		}
	}
}

func (s *settings) setKeyboardLayout(keys []string) {
	defer s.persistKeyboardNow()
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
	defer s.persistKeyboardNow()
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
	s.setKeyboardLayout(keys)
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

func (s *settings) renderKeycapBadge(cx *el.Context, item keyboardItem, proto string) el.Element {
	face, glyph := keyboardItemCap(item, proto)
	bg, fg := colChromeKey, colOnChrome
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
	compact := s.a.isPhoneLayout(width, height)
	w := min(680, width-40)
	if compact {
		w = width
	}

	padX := float32(18)
	controlHeight := float32(42)
	spacing := float32(16)
	cardPad := float32(16)
	if compact {
		padX = 18
		controlHeight = 36
		spacing = 12
		cardPad = 14
	}
	if height < 500 {
		spacing = 5
	}
	contentW := max(float32(240), w-2*padX-s.a.safeLeft-s.a.safeRight)
	textScale := max(float32(1), cx.TextScale())

	layer := s.activeKeyboardLayer()
	profile := s.activeKeyboardProfile()
	editableKeys := s.currentLayerKeys()
	selectedID := s.keyboardSelected
	selectedIdx := slices.Index(editableKeys, selectedID)

	proto := connection.ProtocolMac
	if profile == "ssh" {
		proto = connection.ProtocolSSH
	} else if s.a.sess != nil && s.a.sess.conn.Proto != connection.ProtocolSSH && s.a.sess.conn.Proto != "" {
		proto = s.a.sess.conn.Proto
	}

	header := s.sheetNavHeader(cx, "Keyboard layout header", "Extra Key Bar", func() { s.keyboard = false })
	profiles := segmentedTrack()
	for _, p := range []struct{ id, label string }{{"desktop", "Desktop"}, {"ssh", "SSH"}} {
		profiles.Child(segmentControl(profile == p.id).ID("kbd-profile-" + p.id).Name("Keyboard profile " + p.id).
			W(el.Dp(0)).Grow().H(el.Dp(36)).OnClick(func() {
			s.keyboardProfile = p.id
			s.keyboardSelected = ""
		}).Child(el.Text(p.label).TextSize(15).Medium().MaxLines(1)))
	}

	mainKeys := keyboardLayerFor(s.prefs, profile, "main")
	buildPresetChoices := func() el.Element {
		row := segmentedTrack()
		for _, pr := range keyboardPresetsFor(profile) {
			pr := pr
			on := slices.Equal(mainKeys, pr.keys)
			btn := segmentControl(on).ID("kbd-preset-" + pr.id).Name("Preset " + pr.label).NoShrink().
				OnClick(func() {
					s.keyboardLayer = "main"
					if pr.id == "desktop-standard" || pr.id == "ssh-standard" {
						s.resetCurrentKeyboardLayer()
					} else {
						s.setKeyboardLayout(pr.keys)
					}
					s.keyboardSelected = ""
				}).Child(el.Text(pr.label).TextSize(13).Medium().MaxLines(1))
			row.Child(btn)
		}
		return row
	}

	cardInnerW := max(float32(220), contentW-2*cardPad)
	layerCols := max(2, min(6, int(cardInnerW/(94*textScale))))
	if !compact && layerCols > 3 && cardInnerW < 600 {
		layerCols = 3
	}
	layerGrid := el.Div().Grid(layerCols).Gap(6)
	for _, choice := range keyboardLayerChoices {
		cid := choice.id
		selected := layer == cid
		fill, border, ink, _ := nativeSelectionColors(selected, false)
		btn := control().Selected(selected).Name("Edit keyboard layer " + cid).MinH(el.Dp(controlHeight)).Py(5).Px(8).
			Rounded(10).Bg(fill).TextColor(ink).Center().CursorPointer().OnClick(func() {
			s.keyboardLayer = cid
			s.keyboardSelected = ""
		}).Child(el.Text(keyboardLayerTitle(cid)).TextSize(13).Medium().MaxLines(1))
		if selected {
			btn.Border(1.5, border)
		}
		layerGrid.Child(btn)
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

	palette := dockPalette(profile == "ssh", s.prefs)
	previewStrip := el.Div().Name("Keyboard layout preview").NoShrink().RoundedCorners(0, 0, 22, 22).Bg(palette.surface).
		Child(s.previewDock.keyboardRowInteractive(cx, s.prefs, layer, contentW, height, true, nil, func(id string) {
			if slices.Contains(editableKeys, id) {
				s.keyboardEditing = true
				s.keyboardSelected = id
			}
		}))

	inspector := el.Div().MinH(el.Dp(46)).Row().Items(el.Center).Px(10).Gap(6).TextColor(colInk)
	if selectedIdx >= 0 && selectedID != "" {
		selItem, _ := keyboardItemByID(selectedID)
		canLeft := selectedIdx > 0
		canRight := selectedIdx < len(editableKeys)-1
		canRemove := !(layer == "main" && selectedID == "collapse")

		inspector.Child(
			el.Text(fmt.Sprintf("%s · %d/%d", keyboardItemTitle(selItem), selectedIdx+1, len(editableKeys))).
				TextSize(12).Medium().MaxLines(1).Grow(),
		)

		actionBtn := func(id, name, label, ic string, enabled bool, fn func()) el.Element {
			bg, fg := colEditor, colInk
			if !enabled {
				fg = colMuted
			}
			var inner el.Element
			if ic != "" {
				inner = icon(cx, ic, 15, fg)
			} else {
				inner = el.Text(label).TextSize(12).Medium()
			}
			b := control().ID(id).Name(name).H(el.Dp(36)).MinW(el.Dp(36)).Px(8).NoShrink().Rounded(6).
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
			inspector.Child(el.Text("Pinned").TextSize(11).TextColor(colMuted).Px(6))
		}
	} else {
		inspector.Child(el.Text("No keys in this row.").TextSize(12).TextColor(colMuted))
	}

	previewCard := el.Div().NoShrink().Bg(colSurface).Rounded(22)
	if s.keyboardEditing {
		previewCard.Child(s.keyboardOrder(cx, editableKeys, selectedID, proto, contentW, palette))
		if selectedIdx >= 0 {
			previewCard.Child(el.Div().H(el.Dp(1)).Mx(10).Bg(colDivider), inspector)
		}
	} else {
		previewCard.Child(s.keyboardPreviewCanvas(cx, profile == "ssh"), previewStrip)
	}

	presetName := "Custom"
	for _, preset := range keyboardPresetsFor(profile) {
		if slices.Equal(mainKeys, preset.keys) {
			presetName = preset.label
			break
		}
	}
	chevron := "hide-toolbar-bottom"
	if s.keyboardOptions {
		chevron = "hide-toolbar"
	}
	options := el.Div().NoShrink().Rounded(22).Bg(colSurface).Child(
		control().Name("Layout options").MinH(el.Dp(50)).Px(cardPad).Row().Items(el.Center).Gap(8).
			CursorPointer().OnClick(func() { s.keyboardOptions = !s.keyboardOptions }).Child(
			el.Text("Layout").TextSize(15).Medium().Grow(),
			el.Text(presetName+" · "+keyboardLayerTitle(layer)).TextSize(13).TextColor(colMuted).MaxLines(1),
			icon(cx, chevron, 14, colMuted),
		),
	)
	if s.keyboardOptions {
		options.Child(el.Div().H(el.Dp(1)).Mx(cardPad).Bg(colDivider),
			el.Div().P(cardPad).Gap(8).Child(
				el.Div().Row().Items(el.Center).Gap(8).Child(
					el.Text("Preset").TextSize(13).TextColor(colMuted),
					el.Div().ID("kbd-preset-scroll").ScrollX().Scrollbars(el.ScrollbarHidden).Child(buildPresetChoices()),
				), layerGrid,
			),
		)
	}
	if activeDarkTheme {
		previewCard.Border(1, colDivider)
		options.Border(1, colDivider)
	}

	bodyChildren := []el.Element{profiles, previewCard}
	editLabel := "Edit key bar"
	if s.keyboardEditing {
		editLabel = "Finish editing"
	}
	edit := control().Name(editLabel).MinH(el.Dp(50)).Px(cardPad).Row().Items(el.Center).Gap(8).CursorPointer().OnClick(func() {
		s.keyboardEditing = !s.keyboardEditing
		s.keyboardAdding, s.keyboardOptions = false, false
		s.keyboardSelected = ""
	}).Child(el.Text(editLabel).TextSize(15).Medium().TextColor(colAccent).Grow())
	if !s.keyboardEditing {
		edit.Child(icon(cx, "hide-toolbar-right", 15, colMuted))
	}
	actions := el.Div().NoShrink().Bg(colSurface).Rounded(22)
	if activeDarkTheme {
		actions.Border(1, colDivider)
	}
	if s.keyboardEditing {
		if !s.keyboardAdding {
			actions.Child(control().Name("Add keys").MinH(el.Dp(50)).Px(cardPad).Row().Items(el.Center).CursorPointer().
				OnClick(func() { s.keyboardAdding = true }).Child(el.Text("Add keys").TextSize(15).Grow(), icon(cx, "plus", 16, colAccent)),
				el.Div().H(el.Dp(1)).Ml(cardPad).Bg(colDivider))
		}
		if s.keyboardAdding {
			bodyChildren = append(bodyChildren, s.keyboardCatalog(cx, editableKeys, proto, cardInnerW, cardPad, controlHeight))
		}
		bodyChildren = slices.Insert(bodyChildren, 1, el.Element(options))
	}
	actions.Child(edit)
	if s.isCurrentLayerCustomized() {
		actions.Child(el.Div().H(el.Dp(1)).Ml(cardPad).Bg(colDivider),
			control().Name("Restore default layout").MinH(el.Dp(50)).Px(cardPad).Row().Items(el.Center).CursorPointer().
				OnClick(s.resetCurrentKeyboardLayer).Child(el.Text("Restore default").TextSize(15).TextColor(colMuted)))
	}
	bodyChildren = append(bodyChildren, actions)
	if !s.keyboardEditing && !s.a.desktop {
		mode := s.prefs.KeyBarMode
		modes := segmentedTrack().Name("Key bar placement")
		for _, opt := range []struct{ id, label string }{{"", "Floating"}, {"fixed", "Fixed"}, {"auto", "Auto-hide"}} {
			modes.Child(segmentControl(mode == opt.id).W(el.Dp(0)).Grow().H(el.Dp(34)).Name("Key bar " + opt.label).OnClick(func() { s.prefs.KeyBarMode = opt.id; s.persistNow() }).Child(el.Text(opt.label).TextSize(13).Medium().MaxLines(1)))
		}
		hint := "Drag the handle to move the bar. It floats above your session."
		if mode == "fixed" {
			hint = "Reserve space for the bar below the session."
		} else if mode == "auto" {
			hint = "The floating bar collapses after 4 seconds of inactivity with the keyboard closed."
		}
		placement := el.Div().NoShrink().Bg(colSurface).Rounded(22).Px(cardPad).Py(12).Gap(8).Child(el.Text("Key Bar Position").TextSize(15).Medium(), modes, el.Text(hint).TextSize(12).TextColor(colMuted).LineHeight(1.35))
		if activeDarkTheme {
			placement.Border(1, colDivider)
		}
		bodyChildren = append(bodyChildren, placement)
		offset := s.prefs.KeyboardBottomOffset
		if offset != "low" && offset != "high" {
			offset = "standard"
		}
		offsetTrack := segmentedTrack().Name("Keyboard bar height")
		for _, opt := range []struct{ id, label string }{
			{"low", "Compact"},
			{"standard", "Standard"},
			{"high", "Tall"},
		} {
			opt := opt
			offsetTrack.Child(segmentControl(offset == opt.id).ID("kbd-offset-" + opt.id).Name("Keyboard bar height " + opt.label).
				OnClick(func() {
					if opt.id == "standard" {
						s.prefs.KeyboardBottomOffset = ""
					} else {
						s.prefs.KeyboardBottomOffset = opt.id
					}
					s.persistNow()
				}).Child(el.Text(opt.label).TextSize(13).Medium().MaxLines(1)))
		}
		offsetCard := el.Div().NoShrink().Bg(colSurface).Rounded(22).Px(cardPad).Py(12).Gap(6).Child(
			el.Div().Row().Items(el.Center).Gap(8).Child(
				el.Text("Key Bar Height").TextSize(15).Medium().Grow(),
				offsetTrack,
			),
			el.Text("Adjusts the extra key row height (38 / 44 / 56 dp) for comfortable thumb taps.").TextSize(12).TextColor(colMuted).LineHeight(1.35),
		)
		if activeDarkTheme {
			offsetCard.Border(1, colDivider)
		}
		bodyChildren = append(bodyChildren, offsetCard)
	}
	if s.err != "" {
		bodyChildren = append(bodyChildren, el.Text(s.err).TextSize(13).TextColor(colStatusInk))
	}

	page := s.sheetFrame(cx, "Keyboard layout settings",
		header,
		el.Div().ID("keyboard-layout-scroll").Name("Keyboard layout content").H(el.Dp(0)).Grow().ScrollY().Pl(padX+s.a.safeLeft).Pr(padX+s.a.safeRight).Pt(6).Pb(24+s.a.safeBottom).Gap(spacing).Child(bodyChildren...),
	)
	return el.Div().Decorate(func(gtx core.C, draw func()) {
		draw()
		s.observeEdgeSwipeBack(gtx, func() { s.keyboard = false })
	}).Child(page)
}

const keyboardSampleHeight = 88

func (s *settings) keyboardPreviewCanvas(cx *el.Context, ssh bool) el.Element {
	canvas := el.Div().Name("Keyboard sample canvas").NoShrink().H(el.Dp(keyboardSampleHeight)).RoundedCorners(22, 22, 0, 0)
	if ssh {
		return canvas.Bg(terminalColors(s.prefs.TerminalTheme).background).Px(14).Justify(el.Center).
			Child(s.terminalPreviewCanvas(14))
	}

	// A selected folder shows where a desktop keyboard shortcut would apply.
	return canvas.Bg(darkPalette.sidebar).Center().Child(
		icon(cx, "folder", 32, darkPalette.ink),
		el.Div().Mt(4).Px(7).Py(2).Rounded(4).Bg(darkPalette.accent).Child(
			el.Text("Documents").TextSize(12).Medium().TextColor(colWhite),
		),
	)
}

func (s *settings) keyboardOrder(cx *el.Context, editableKeys []string, selectedID, proto string, contentW float32, palette uiPalette) el.Element {
	// In edit mode the bar wraps, so offscreen keys can also be picked up and moved.
	width := contentW - 12
	columns := max(1, int(width/(46*max(1, cx.TextScale()))))
	cellHeight := float32(44)
	cellWidth := width / float32(columns)
	list := el.Div().ID("keyboard-arrangement-grid").Name("Keyboard arrangement grid").Px(6).Py(4).Grid(columns)
	for i, id := range editableKeys {
		item, _ := keyboardItemByID(id)
		isSelected := id == selectedID
		isDragging := s.keyboardDragging && (i == s.keyboardDrag || i == s.keyboardTarget)

		cell := control().Selected(isSelected).ID("layout-" + id).Name("Layout key " + id).H(el.Dp(cellHeight)).Rounded(12).
			Center().TextColor(palette.ink)
		if isDragging || isSelected {
			cell.Bg(palette.field).Border(1.5, palette.accent)
		}

		cell.DragAccept(func(dx, dy float32) bool {
			return math.Abs(float64(dx)) > math.Abs(float64(dy))*1.2
		}).OnDrag(func(ev el.DragEvent) {
			col := i%columns + int(math.Floor(float64(ev.X/cellWidth)))
			row := i/columns + int(math.Floor(float64(ev.Y/cellHeight)))
			target := max(0, min(len(editableKeys)-1, row*columns+max(0, min(columns-1, col))))
			switch ev.Kind {
			case el.DragStart:
				s.keyboardDragging = true
				s.keyboardDrag, s.keyboardTarget = i, i
				s.keyboardSelected = id
			case el.DragMove:
				s.keyboardTarget = target
			case el.DragEnd:
				s.keyboardDragging = false
				if !ev.Canceled && target != i {
					current := s.currentLayerKeys()
					if i < len(current) && target < len(current) && current[i] == id {
						current = slices.Delete(current, i, i+1)
						s.setKeyboardLayout(slices.Insert(current, target, id))
					}
				}
			}
		})
		face, glyph := keyboardItemCap(item, proto)
		var cap el.Element = el.Text(face).TextSize(13).Medium().MaxLines(1)
		if glyph != "" {
			cap = icon(cx, glyph, 17, palette.ink)
		}
		cell.CursorPointer().OnClick(func() { s.keyboardSelected = id }).Child(cap)
		list.Child(cell)
	}
	if len(editableKeys) == 0 {
		list.Child(el.Text("No keys in this row.").TextSize(13).TextColor(colMuted).Py(4))
	}

	return el.Div().Bg(palette.surface).Rounded(22).Gap(2).Child(el.Text("Drag to reorder, or tap a key.").TextSize(12).TextColor(palette.muted).Px(14).Pt(12), list)
}

func (s *settings) keyboardCatalog(cx *el.Context, editableKeys []string, proto string, cardInnerW, cardPad, controlHeight float32) el.Element {
	textScale := max(1, cx.TextScale())
	activeCat := s.keyboardAddCat
	if activeCat == "" {
		activeCat = "common"
	}
	addHeader := el.Div().MinH(el.Dp(36)).NoShrink().Row().Items(el.Center).Pl(4).Gap(6).Child(
		el.Text("Add keys").TextSize(15).Medium().Grow(),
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
			addHeader.Child(choiceControl(false, false).ID(id).Name(label).H(el.Dp(28)).Px(10).Rounded(7).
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
			}).Child(el.Text(label).TextSize(12).Medium()))
		}
		if activeCat == "symbols" {
			addBatch("batch-add-digits", "Add 0–9", defaultKeyboardLayer("numbers"))
			addBatch("batch-add-symbols", "Add symbols", defaultKeyboardLayer("symbols"))
		} else {
			addBatch("batch-add-fn", "Add F1–F12", defaultKeyboardLayer("fn"))
		}
	}

	addHeader.Child(control().Name("Done adding keys").MinH(el.Dp(36)).Px(10).Rounded(9).Bg(colSurface).
		Center().CursorPointer().TextColor(colAccent).OnClick(func() { s.keyboardAdding = false }).
		Child(el.Text("Done").TextSize(13).Medium()))

	catCols := 2
	if cardInnerW >= 4*98*textScale {
		catCols = 4
	}
	catTabs := el.Div().Grid(catCols).Gap(6)
	for _, cat := range keyboardAddCategories {
		cid := cat.id
		on := activeCat == cid
		fill, border, ink, _ := nativeSelectionColors(on, false)
		btn := control().Selected(on).ID("add-cat-" + cid).Name("Key category " + cat.label).
			MinH(el.Dp(max(34, controlHeight-6))).Py(4).Px(8).Rounded(10).Bg(fill).TextColor(ink).Center().CursorPointer().
			OnClick(func() { s.keyboardAddCat = cid }).
			Child(el.Text(cat.label).TextSize(12.5).Medium().MaxLines(1))
		if on {
			btn.Border(1.5, border)
		}
		catTabs.Child(btn)
	}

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
			tile := control().Name("Add " + item.id).MinH(el.Dp(controlHeight)).Px(6).Rounded(10).Bg(colEditor).TextColor(colInk).
				Hover(func(st *el.Style) { st.Bg(colField) }).Center().CursorPointer().OnClick(func() { s.insertKeyboardKey(item.id) }).
				Child(el.Text("+ " + face).TextSize(13).Medium().MaxLines(1))
			available.Child(tile)
			continue
		}

		tile := control().Name("Add "+item.id).MinH(el.Dp(controlHeight)).Py(5).Px(10).Rounded(10).Bg(colEditor).TextColor(colInk).
			Hover(func(st *el.Style) { st.Bg(colField) }).Row().Items(el.Center).Gap(6).CursorPointer().
			OnClick(func() { s.insertKeyboardKey(item.id) }).
			Child(
				s.renderKeycapBadge(cx, item, proto),
				el.Text(keyboardItemTitle(item)).TextSize(13).MaxLines(1).Grow(),
				el.Text("+").TextSize(15).Medium().TextColor(colAccent).NoShrink(),
			)
		available.Child(tile)
	}

	addCard := el.Div().NoShrink().Rounded(22).Bg(colSurface)
	if activeDarkTheme {
		addCard.Border(1, colDivider)
	}
	addCard.Child(
		el.Div().P(cardPad).Child(catTabs),
		el.Div().H(el.Dp(1)).Ml(cardPad).Bg(colDivider),
	)
	if unaddedCount > 0 {
		addCard.Child(el.Div().P(cardPad).Child(available))
	} else {
		addCard.Child(el.Div().P(cardPad).Child(el.Text("All keys in this group are already in this row.").TextSize(13).TextColor(colMuted)))
	}

	return el.Div().Gap(8).Child(addHeader, addCard)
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
