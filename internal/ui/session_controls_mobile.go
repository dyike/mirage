package ui

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/connection"
)

// Keep the card above the keyboard dock. In a shallow IME viewport, its
// header and one row of scrolling controls can use the top bar's space.
func (s *sessionView) controlCenterBounds(cx *el.Context) (top, bottom float32) {
	_, height := cx.ViewportSize()
	bottom = height - s.a.safeBottom - 12
	if s.keyBarVisible() {
		bottom -= s.keyboardDockHeight(cx)
	}
	top = min(max(54, s.a.safeTop+52), max(s.a.safeTop, bottom-144))
	return top, bottom
}

// The compact palette has a mode selector, zoom stepper and two rows of actions.
const controlMenuHeight = 204

var (
	ccTileBg  = color.NRGBA{R: 255, G: 255, B: 255, A: 18}
	ccDivider = color.NRGBA{R: 255, G: 255, B: 255, A: 20}
)

type controlCenterColors struct {
	tile, track, divider, ink, muted color.NRGBA
}

func (s *sessionView) controlColors() controlCenterColors {
	if s.a.unifiedNavigation() {
		return controlCenterColors{colField, colLine, colDivider, colInk, colMuted}
	}
	return controlCenterColors{ccTileBg, color.NRGBA{A: 65}, ccDivider, colOnChrome, colChromeDim}
}

// Place the menu beside the docked launcher, including after a drag or rotation.
func (s *sessionView) mobileControlCenter(cx *el.Context) el.Element {
	width, _ := cx.ViewportSize()
	top, bottom := s.controlCenterBounds(cx)
	handle := s.toolbarGeometry(cx, true)
	end := width - s.a.safeRight - 8
	if bottom-top < controlMenuHeight+64 && (!s.keyBarVisible() || s.hasMobileMicrophone()) {
		end = width - s.a.safeRight - fabEdgeInset - fabSize - 4
	}
	start := s.a.safeLeft + 8
	panelW := max(0, min(280, end-start))
	left := max(start, min(end-panelW, handle.at.X+handle.size.X/2-panelW/2))
	preferredHeight := float32(controlMenuHeight)
	maxCardH := float32(360)
	if s.showInfo {
		preferredHeight, maxCardH = 416, 416
	} else if s.panel != "" || s.showHelp {
		preferredHeight = 360
	}
	top = max(top, min(handle.at.Y, bottom-preferredHeight))
	maxH := max(0, min(maxCardH, bottom-top))
	// Consume taps on gaps and labels before they reach the dismiss layer.
	return el.Div().Absolute().Top(top).Left(left).Focusable(false).OnClick(func() {}).Child(s.controlCenterCard(cx, panelW, maxH))
}

func (s *sessionView) controlCenterCard(cx *el.Context, panelW, maxH float32) el.Element {
	colors := s.controlColors()
	pad := float32(6)
	if maxH < 110 {
		pad = 0
	} else if maxH < 200 {
		pad = 4
	}

	headerButton := func(id, name, glyph string, fn func()) el.Element {
		face := el.Div().Size(el.Dp(30)).Rounded(15).Bg(colors.tile).
			Center().Child(icon(cx, glyph, 14, colors.ink))
		return control().ID(id).Name(name).Size(el.Dp(44)).NoShrink().Center().CursorPointer().OnClick(fn).Child(face)
	}
	closeBtn := headerButton("tb-toggle", "Hide toolbar", "close", func() { s.setToolbarHidden(true) })

	subpageTitle, bodyName := "", ""
	var subpageBody el.Element
	switch {
	case s.panel == "zoom":
		subpageTitle, bodyName = "Zoom", "Zoom panel"
		subpageBody = s.zoomPanel(cx)
	case s.panel == "display":
		subpageTitle, bodyName = "Display", "Display settings panel"
		subpageBody = s.displayPanel(cx)
	case s.panel == "input":
		subpageTitle, bodyName = "Input Keys", "Input mode panel"
		subpageBody = s.inputPanel(cx)
	case s.showInfo:
		subpageTitle, bodyName = "Connection Info", "Connection information"
		s.sampleConnectionStats(time.Now())
		cx.Poll(&s.bitrate, time.Second, func() bool {
			changed := s.sampleRates(time.Now())
			statsChanged := s.sampleConnectionStats(time.Now())
			return changed || statsChanged || s.conn.Proto == connection.ProtocolRDP
		})
		pinLabel, pinName := "Pin HUD", "Pin connection info"
		pinBg, pinInk := colors.tile, colors.ink
		if s.infoPinned {
			pinLabel, pinName = "Pinned", "Unpin connection info"
			pinBg, pinInk = colAccent, colWhite
		}
		pinBtn := control().ID("session-pin-info").Name(pinName).Selected(s.infoPinned).Grow().W(el.Dp(0)).H(el.Dp(sessionControlSize)).
			Rounded(12).Bg(pinBg).TextColor(pinInk).Row().Center().Gap(6).CursorPointer().OnClick(func() {
			s.infoPinned = !s.infoPinned
			if s.infoPinned {
				s.setToolbarHidden(true)
			}
		}).Child(
			icon(cx, "pin", 14, pinInk),
			el.Text(pinLabel).TextSize(12.5).Medium().MaxLines(1),
		)
		copyLabel := "Copy"
		copyBg, copyInk := colors.tile, colors.ink
		if s.copied == "session-copy-info" {
			copyLabel = "Copied"
			copyBg, copyInk = color.NRGBA{R: 48, G: 209, B: 88, A: 55}, colOnline
			cx.AfterEnabled("session-copy-info", s.copyRevision, 1500*time.Millisecond, func() {
				if s.copied == "session-copy-info" {
					s.copied = ""
				}
			})
		}
		copyBtn := control().ID("session-copy-info").Name("Copy connection information").Grow().W(el.Dp(0)).H(el.Dp(sessionControlSize)).
			Rounded(12).Bg(copyBg).TextColor(copyInk).Row().Center().Gap(6).CursorPointer().OnClick(func() {
			value := s.connectionInfoText()
			el.WriteClipboard(value)
			s.screen.lastClip = value
			if input, ok := s.screen.input.(interface{ IgnoreClipboardText(string) }); ok {
				input.IgnoreClipboardText(value)
			}
			s.copied, s.copyRevision = "session-copy-info", s.copyRevision+1
		}).Child(
			icon(cx, "copy", 14, copyInk),
			el.Text(copyLabel).TextSize(12.5).Medium().MaxLines(1),
		)
		rows := el.Div().Rounded(14).Bg(colors.tile)
		fields := s.connectionInfoFields(s.infoStats)
		for i, field := range fields {
			if i > 0 {
				rows.Child(el.Div().H(el.Dp(0.5)).Ml(10).Bg(colors.divider))
			}
			rows.Child(el.Div().Name(field.name).Row().Items(el.Center).Px(10).Py(3.5).Gap(8).Child(
				el.Text(field.label).TextSize(11).TextColor(colors.muted).NoShrink(),
				el.Div().Grow().Row().Justify(el.End).Child(
					connectionValue(field.value).TextSize(11).Medium().TextColor(colors.ink).MaxLines(1),
				),
			))
		}
		subpageBody = el.Div().ID("session-info").Gap(6).Child(
			rows,
			el.Div().Row().Gap(6).Child(pinBtn, copyBtn),
		)
	case s.showHelp:
		subpageTitle, bodyName = "Gestures", "Gestures help"
		rows := [][2]string{
			{"1 finger drag", "Move pointer (Trackpad) or drag (Touch)"},
			{"1 finger tap", "Left click"},
			{"2 finger tap", "Right click"},
			{"2 finger drag", "Scroll / pan"},
			{"2 finger pinch", "Zoom in or out"},
		}
		if s.screen.onThreeFingerEdit != nil {
			rows = append(rows,
				[2]string{"3 finger drag", "Select text (Trackpad)"},
				[2]string{"3 finger pinch", "Pinch in to copy, spread out to paste"},
				[2]string{"3 finger tap", "Open the editing menu"},
			)
		}
		if s.a.desktop {
			subpageTitle, bodyName = "Desktop controls", "Desktop controls help"
			rows = [][2]string{
				{"Remote input", "Click the desktop to send mouse and keyboard input."},
				{"Special keys", "Show shortcuts and function keys above the desktop."},
				{"Sessions", "Select a tab to switch, or use + to open another session."},
			}
		}
		list := el.Div().Rounded(14).Bg(colors.tile)
		for i, r := range rows {
			if i > 0 {
				list.Child(el.Div().H(el.Dp(0.5)).Ml(12).Bg(colors.divider))
			}
			list.Child(el.Div().Px(12).Py(8).Gap(2).Child(
				el.Text(r[0]).TextSize(13).Medium().TextColor(colors.ink),
				el.Text(r[1]).TextSize(11.5).TextColor(colors.muted),
			))
		}
		subpageBody = list
	}

	header := el.Div().Row().Items(el.Center).Gap(6).NoShrink()
	if subpageBody == nil {
		header.Child(s.mobilePointerModes(cx), closeBtn)
	} else {
		back := headerButton("cc-back", "Back to controls", "hide-toolbar-left", func() {
			s.panel, s.showInfo, s.showHelp = "", false, false
			if s.a.desktop {
				s.panel = "more"
			}
		})
		header.Child(back, el.Div().Grow().Center().Child(el.Text(subpageTitle).TextSize(15).Bold().MaxLines(1)), closeBtn)
	}
	card := el.Div().Name("Session toolbar").ID("session-toolbar").Rounded(24).W(el.Dp(panelW)).MaxH(el.Dp(maxH)).P(pad).TextColor(colors.ink)
	if s.a.unifiedNavigation() {
		card.Bg(colSurface).Border(1, colors.divider).Shadow(theme.ElevationLg)
	} else if nativeGlassActive() {
		// Translucent dark Liquid Glass over the live desktop so the menu feels
		// light and floating rather than a heavy opaque slab.
		surfaceGlass(card, color.NRGBA{R: 26, G: 28, B: 34, A: 145})
	} else {
		card.Bg(color.NRGBA{R: 26, G: 28, B: 34, A: 215}).Border(0.5, color.NRGBA{R: 255, G: 255, B: 255, A: 30})
	}
	gap := float32(4)
	if maxH < 150 {
		gap = 0
	} else if maxH < 200 {
		gap = 2
	}
	scrollID := "cc-main-scroll"
	isSubpage := subpageBody != nil
	if !isSubpage {
		bodyName = "Session controls"
		subpageBody = s.mobileControlActions(cx, maxH < controlMenuHeight)
	} else {
		scrollID = "cc-scroll-" + subpageTitle
	}
	headerReserve := float32(46)
	if isSubpage {
		headerReserve = 48
	}
	body := el.Div().ID(scrollID).Name(bodyName).MaxH(el.Dp(max(0, maxH-2*pad-gap-headerReserve))).ScrollY().Scrollbars(el.ScrollbarHidden).Child(subpageBody)
	if s.panel == "input" && s.inputSwitchEdit.open {
		body.Decorate(func(gtx core.C, draw func()) {
			s.inputSwitchEdit.fieldScroll.reveal(cx, gtx, scrollID, body, []editorField{{id: "input-switch-custom-text", row: s.inputSwitchEdit.field}})
			draw()
		})
	}
	if isSubpage {
		card.Gap(gap).Child(header, el.Div().H(el.Dp(0.5)).NoShrink().Bg(colors.divider), body)
	} else {
		card.Gap(gap).Child(header, body)
	}

	return card
}

func (s *sessionView) mobilePointerModes(cx *el.Context) el.Element {
	colors := s.controlColors()
	modeButton := func(id, label, glyph string, mode pointerMode) el.Element {
		on := mode == s.screen.mode
		bg, ink := color.NRGBA{}, colors.muted
		if on {
			bg, ink = colAccent, colWhite
		}
		face := el.Div().Grow().H(el.Dp(32)).Rounded(9).Bg(bg).Row().Center().Gap(6).Child(
			icon(cx, glyph, 15, ink), el.Text(label).TextColor(ink).TextSize(13).Medium(),
		)
		return control().ID(id).Name(label + " mode").Selected(on).Grow().W(el.Dp(0)).H(el.Dp(44)).
			Row().Items(el.Center).CursorPointer().OnClick(func() { s.screen.setMode(mode) }).Child(face)
	}
	return el.Div().Row().Grow().Px(2).Gap(2).Rounded(11).Bg(colors.tile).Child(
		modeButton("cc-trackpad", "Trackpad", "trackpad", modeTrackpad),
		modeButton("cc-touch", "Touch", "hand", modeTouch),
	)
}

func (s *sessionView) mobileControlActions(cx *el.Context, compact bool) el.Element {
	colors := s.controlColors()
	shortcutH := float32(44)
	actionH := float32(44)
	shortcut := func(id, name, label, glyph string, fn func()) el.Element {
		return control().ID(id).Name(name).Grow().W(el.Dp(0)).H(el.Dp(shortcutH)).Rounded(12).
			Bg(colors.tile).
			Row().Center().Gap(6).CursorPointer().OnClick(fn).Child(
			icon(cx, glyph, 16, colors.ink),
			el.Text(label).TextSize(12.5).Medium().MaxLines(1),
		)
	}
	shortcuts := el.Div().Row().Gap(6)
	if s.skydive == nil {
		shortcuts.Child(shortcut("tb-display", "Display settings", "Display", "monitor", func() { s.toggle("display") }))
	}
	shortcuts.Child(
		shortcut("session-info-toggle", "Show connection information", "Info", "info", func() { s.showInfo, s.panel, s.showHelp, s.introDismissed = true, "", false, true }),
	)
	action := func(id, name, label, glyph string, fn func()) el.Element {
		return control().ID(id).Name(name).Grow().W(el.Dp(0)).H(el.Dp(actionH)).Rounded(12).
			Bg(colors.tile).
			Row().Center().Gap(6).CursorPointer().OnClick(fn).Child(
			icon(cx, glyph, 15, colors.ink),
			el.Text(label).TextSize(12.5).Medium(),
		)
	}
	actions := el.Div().Row().Gap(4).Child(action("tb-refresh", "Refresh screen", "Refresh", "refresh", func() {
		s.refresh()
		s.setToolbarHidden(true)
	}))
	if s.a.pipAllowed() {
		actions.Child(action("tb-pip", "Picture-in-Picture", "PiP", "pip", func() {
			s.setToolbarHidden(true)
			size := s.size
			if size.X <= 0 || size.Y <= 0 {
				size = image.Pt(16, 9)
			}
			s.screen.pushPiPSnapshot()
			s.a.enterPiP(size.X, size.Y)
		}))
	}
	if compact && s.skydive == nil {
		_, percentage := s.screen.zoomControls()
		actions.Child(action("tb-zoom", "Zoom", fmt.Sprintf("%.0f%%", percentage), "zoom", func() { s.toggle("zoom") }))
	}
	body := el.Div().Gap(4)
	if s.skydive != nil {
		body.Child(el.Div().Row().Center().H(el.Dp(44)).Gap(6).Child(icon(cx, "waveform", 16, colors.muted), el.Text("Skydive · View locked").TextSize(13).TextColor(colors.muted)))
	} else if !compact {
		body.Child(s.mobileZoomRow(cx))
	}
	body.Child(shortcuts, actions)
	if s.a.desktop {
		body.Child(el.Div().Row().Gap(6).Child(
			shortcut("desktop-keys", "Special keys", "Keys", "keyboard", func() {
				s.setToolbarHidden(true)
				s.toggleDesktopKeys()
			}),
			shortcut("tb-input", "Input", "Input", "trackpad", func() { s.toggle("input") }),
			shortcut("desktop-help", "Desktop controls", "Help", "help", func() { s.showHelp, s.panel = true, "" }),
		))
	}
	return body
}

func (s *sessionView) mobileZoomRow(cx *el.Context) el.Element {
	colors := s.controlColors()
	zoom, percentage := s.screen.zoomControls()
	step := func(id, name string, face el.Element, value float32, disabled bool) el.Element {
		return control().ID(id).Name(name).Disabled(disabled).MinW(el.Dp(44)).Px(6).H(el.Dp(44)).Center().CursorPointer().OnClick(func() {
			s.screen.setZoom(value)
		}).Child(face)
	}
	return el.Div().Row().Rounded(12).Bg(colors.tile).Items(el.Center).Child(
		control().ID("tb-zoom").Name("Zoom").Grow().H(el.Dp(44)).Pl(10).Row().Items(el.Center).Gap(7).CursorPointer().
			OnClick(func() { s.toggle("zoom") }).Child(icon(cx, "zoom", 16, colors.muted), connectionValue(fmt.Sprintf("%.0f%%", percentage)).TextSize(13.5).Medium(), icon(cx, "hide-toolbar-right", 12, colors.muted)),
		el.Div().Row().Child(
			step("cc-zoom-out", "Zoom out", el.Text("−").TextSize(17), zoom-0.25, zoom <= 0.5),
			step("cc-zoom-in", "Zoom in", el.Text("+").TextSize(17), zoom+0.25, zoom >= 4)),
		step("cc-zoom-reset", "Reset zoom", icon(cx, "reset-zoom", 16, colors.muted), 1, zoom == 1),
	)
}
