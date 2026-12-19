package ui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
)

const (
	sessionPanelWidth     = 300
	sessionPanelMaxHeight = 360
	sessionInfoMaxHeight  = 320
)

func sessionPanelSurface(name string) *el.DivEl {
	return el.Div().Name(name).Rounded(20).Bg(theme.RGB(0x1C1E24)).Border(1, color.NRGBA{R: 255, G: 255, B: 255, A: 26}).
		TextColor(colOnChrome).Shadow(theme.ElevationLg)
}

func (s *sessionView) toolPanel(cx *el.Context, name, title string) *el.DivEl {
	width, _ := cx.ViewportSize()
	if s.a.unifiedNavigation() {
		return el.Div().Gap(12)
	}
	if s.a.desktop {
		// The desktop popup owns scrolling; do not nest the mobile 360 dp
		// scroll area inside it or leave most of a tall window unused.
		return el.Div().Name(name).W(el.Dp(min(384, width-16) - 26)).Gap(10).
			Child(el.Text(title).TextSize(14).Bold())
	}
	if !s.hideBar && !s.autoHideBar {
		// Embedded inline inside mobileControlCenter (which already provides
		// the card surface, scroll container, back button, and title).
		return el.Div().Gap(12)
	}
	return sessionPanelSurface(name).W(el.Dp(min(320, width-28))).
		MaxH(el.Dp(s.panelHeight(cx))).ScrollY().P(16).Gap(12).
		Child(el.Text(title).TextSize(15).Bold())
}

func (s *sessionView) copyButton(cx *el.Context, id, name string, text func() string) *el.DivEl {
	label := "Copy"
	if s.copied == id {
		label = "Copied"
		cx.AfterEnabled(id, s.copyRevision, 1500*time.Millisecond, func() {
			if s.copied == id {
				s.copied = ""
			}
		})
	}
	return control().ID(id).Name(name).Size(el.Dp(sessionControlSize)).NoShrink().Rounded(7).Bg(colChromeKey).
		TextColor(colOnChrome).Center().CursorPointer().OnClick(func() {
		value := text()
		el.WriteClipboard(value)
		// Refocusing the canvas must not sync diagnostic text back to
		// the remote clipboard as if it were ordinary copied content.
		s.screen.lastClip = value
		if input, ok := s.screen.input.(interface{ IgnoreClipboardText(string) }); ok {
			input.IgnoreClipboardText(value)
		}
		s.copied, s.copyRevision = id, s.copyRevision+1
	}).Child(el.Text(label).TextSize(11))
}

// Copy the same concise fields shown in the card, sampled at click time.
func (s *sessionView) connectionInfoText() string {
	var text strings.Builder
	text.WriteString("Mirage connection information\n")
	for _, field := range s.connectionInfoFields(s.client.ConnectionStats()) {
		text.WriteString(field.label + ": " + field.value + "\n")
	}
	return text.String()
}

// Information shares the toolbar's drag and collapse controls, so no fixed
// launcher is left covering a corner of the remote screen.
func (s *sessionView) informationButton(cx *el.Context) el.Element {
	name, ic := "Show connection information", "info"
	if s.showInfo {
		name, ic = "Hide connection information", "close"
	}
	return s.tool(cx, "session-info-toggle", name, ic, s.showInfo, func() {
		s.showInfo = !s.showInfo
		s.panel, s.showHelp, s.introDismissed = "", false, true
		if s.screen.keyboard {
			s.screen.focusKeyboard()
		}
	})
}

// Messages use the same free regions as connection details. Keep their dismiss
// button fixed while long errors scroll, and defer them while another panel is
// open instead of stacking several opaque cards over the remote desktop.
func (s *sessionView) sessionNotice(cx *el.Context, bar toolbarBox) el.Element {
	if s.notice == "" || s.showInfo || s.showHelp || s.panel != "" {
		return nil
	}
	if s.noticeAutoHide {
		rev := s.noticeRevision
		cx.AfterEnabled("session-notice-auto-hide", rev, 5*time.Second, func() {
			if s.noticeRevision == rev {
				s.notice, s.noticeAutoHide = "", false
			}
		})
	}
	at, size := s.informationGeometry(cx, bar)
	if size.Y < 48 {
		return nil
	}
	return el.Div().Absolute().Left(at.X).Top(at.Y).Child(
		el.Div().Name("Session message").W(el.Dp(size.X)).MaxH(el.Dp(min(96, size.Y))).Row().P(2).Gap(4).Rounded(10).Bg(colChrome).Child(
			el.Div().Grow().MaxH(el.Dp(min(92, size.Y-4))).ScrollY().P(6).Child(el.Text(s.notice).TextSize(12)),
			s.copyButton(cx, "session-copy-message", "Copy session message", func() string { return s.notice }),
			control().NoShrink().Size(el.Dp(sessionControlSize)).Center().CursorPointer().Name("Dismiss session message").OnClick(func() { s.notice = "" }).Child(icon(cx, "close", 18, colOnChrome)),
		),
	)
}

// Give details enough room on phones as well as tablets. Choose space beside
// or below a docked toolbar so neither panel covers the other's controls.
func (s *sessionView) informationGeometry(cx *el.Context, bar toolbarBox) (f32.Point, f32.Point) {
	space := s.toolbarSpace(cx)
	left, top, right, bottom := float32(12), float32(12), space.X+12, space.Y+12
	maxHeight := min(float32(sessionInfoMaxHeight), max(24, space.Y*0.8))
	type region struct{ left, top, right, bottom float32 }
	// Consider the free regions around the toolbar, with no reserved corner.
	bases := []region{{left, top, right, bottom}}
	var candidates []region
	for _, base := range bases {
		if bar.at.X < base.right && bar.at.X+bar.size.X > base.left && bar.at.Y < base.bottom && bar.at.Y+bar.size.Y > base.top {
			candidates = append(candidates,
				region{base.left, base.top, min(base.right, bar.at.X-12), base.bottom},
				region{max(base.left, bar.at.X+bar.size.X+12), base.top, base.right, base.bottom},
				region{base.left, base.top, base.right, min(base.bottom, bar.at.Y-12)},
				region{base.left, max(base.top, bar.at.Y+bar.size.Y+12), base.right, base.bottom},
			)
		} else {
			candidates = append(candidates, base)
		}
	}
	bestAt, bestSize, area, distance := f32.Point{}, f32.Point{}, float32(-1), float32(0)
	for _, candidate := range candidates {
		maxWidth := min(float32(sessionPanelWidth), space.X)
		w, h := min(maxWidth, candidate.right-candidate.left), min(maxHeight, candidate.bottom-candidate.top)
		at := f32.Pt(max(candidate.left, min(bar.at.X, candidate.right-w)), max(candidate.top, min(bar.at.Y, candidate.bottom-h)))
		delta := at.Sub(bar.at)
		d := delta.X*delta.X + delta.Y*delta.Y
		if w >= 80 && h >= 22 && (w*h > area || w*h == area && d < distance) {
			bestAt, bestSize, area, distance = at, f32.Pt(w, h), w*h, d
		}
	}
	return bestAt, bestSize
}

func (s *sessionView) choices(title string, options [][2]string, selected string, change func(string)) el.Element {
	columns := len(options)
	if columns == 4 {
		columns = 2
	}
	row := el.Div().Grid(columns).Gap(6)
	for _, option := range options {
		button := choiceControl(selected == option[0], !s.a.unifiedNavigation()).ID("display-" + title + "-" + option[0]).H(el.Dp(sessionControlSize)).Rounded(8).Center().CursorPointer().
			Name(option[1]).Disabled(s.next != nil).
			OnClick(func() { change(option[0]) }).Child(el.Text(option[1]).TextSize(12))
		row.Child(button)
	}
	return el.Div().Gap(6).Child(el.Text(title).TextSize(11).TextColor(s.controlColors().muted), row)
}

func (s *sessionView) inputPanel(cx *el.Context) el.Element {
	panel := s.toolPanel(cx, "Input mode panel", "Input mode")
	if s.a.desktop {
		label, active, click := s.microphoneAction()
		if click != nil {
			panel.Child(sessionAction(cx, "session-microphone", label, "", active, 36, 12, 16, click))
		}
	}
	if !s.a.unifiedNavigation() && (s.a.desktop || s.hideBar || s.autoHideBar) {
		for _, option := range []struct {
			mode               pointerMode
			id, name, ic, hint string
		}{
			{modeTrackpad, "tb-trackpad", "Trackpad mode", "trackpad", "Move pointer; two fingers scroll."},
			{modeTouch, "tb-touch", "Touch mode", "hand", "Tap to click; two fingers pan or scroll."},
		} {
			on := s.screen.mode == option.mode
			_, ink, captionInk := choiceColors(on, true)
			button := choiceControl(on, true).ID(option.id).Name(option.name).Row().MinH(el.Dp(44)).P(4).Gap(8).Rounded(8).
				CursorPointer().OnClick(func() {
				s.screen.setMode(option.mode)
				s.panel = ""
			}).Child(icon(cx, option.ic, 20, ink),
				el.Div().Grow().Gap(2).Child(el.Text(option.name).TextSize(12).Medium(), el.Text(option.hint).TextSize(11).TextColor(captionInk)))
			panel.Child(button)
		}
	}
	if s.a.desktop && s.conn.Proto == connection.ProtocolMac {
		on := s.a.store.PreferencesSnapshot().SwapAltCommand
		if s.swapAltSwitch == nil {
			s.swapAltSwitch = kit.Switch("", on).Color(colOnline).FocusRing(false)
		}
		sw := s.swapAltSwitch
		sw.SetValue(on)
		sw.OnChange(func(enabled bool) {
			s.screen.releaseAll()
			s.screen.swapAltCommand = enabled
			prefs := s.a.store.Preferences()
			prefs.SwapAltCommand = enabled
			if err := s.a.store.SetPreferences(prefs); err != nil {
				s.report("Couldn't save Alt/Command mapping: " + err.Error())
			}
		})
		panel.Child(el.Div().Row().Items(el.Center).Gap(8).Child(
			el.Div().Grow().Gap(2).Child(
				el.Text("Use Alt as ⌘ Command").TextSize(12).Medium(),
				el.Text("Maps Alt to Command on Mac so host Super shortcuts stay free.").TextSize(11).TextColor(s.controlColors().muted).LineHeight(1.4),
			),
			sw.Render(cx),
		))
	}
	panel.Child(s.choices("Copy and paste keys", [][2]string{{connection.ShortcutCommand, "⌘ Command"}, {connection.ShortcutControl, "Ctrl"}}, s.conn.ShortcutKey(), s.changeShortcut))
	panel.Child(inputSwitchPicker(s.a, cx, "input-switch-", s.conn.Proto, s.conn.InputSwitchKey(), &s.inputSwitchEdit, !s.a.unifiedNavigation(), s.next != nil, s.changeInputSwitch))
	return panel
}

// changeInputSwitch saves the shortcut for this computer's input source.
func (s *sessionView) changeInputSwitch(key string) {
	if key == s.conn.InputSwitchKey() {
		return
	}
	s.conn.InputSwitch = key
	profile, ok := s.a.store.Get(s.conn.ID)
	if !ok {
		return // an unsaved connection keeps it for this session
	}
	profile.InputSwitch = key
	if _, err := s.a.store.Put(profile); err != nil {
		s.notice = "Couldn't save your input source preference: " + err.Error()
	}
}

// changeShortcut saves which modifier Copy and Paste send.
func (s *sessionView) changeShortcut(key string) {
	if key == s.conn.ShortcutKey() {
		return
	}
	s.conn.Shortcut = key
	profile, ok := s.a.store.Get(s.conn.ID)
	if !ok {
		return // a connection that was never saved keeps it for this session
	}
	profile.Shortcut = key
	if _, err := s.a.store.Put(profile); err != nil {
		s.notice = "Couldn't save your shortcut preference: " + err.Error()
	}
}

func (s *sessionView) zoomPanel(cx *el.Context) el.Element {
	zoom, percentage := s.screen.zoomControls()
	stepBtn := func(id, name, label string, textSize float32, disabled, grow, highlight bool, fn func()) el.Element {
		bg, ink := color.NRGBA{}, s.controlColors().ink
		if highlight && !disabled {
			bg, ink = color.NRGBA{R: 255, G: 255, B: 255, A: 24}, colWhite
		}
		if disabled && s.a.unifiedNavigation() {
			ink = colMuted
		} else if disabled {
			ink = color.NRGBA{R: 255, G: 255, B: 255, A: 70}
		}
		b := control().ID(id).Name(name).H(el.Dp(sessionControlSize)).MinW(el.Dp(sessionControlSize)).Px(10).
			Rounded(8).Bg(bg).TextColor(ink).Center().CursorPointer().Disabled(disabled).
			OnClick(fn).Child(el.Text(label).TextSize(textSize).Medium())
		if grow {
			b.Grow()
		}
		return b
	}
	vSep := func() el.Element {
		return el.Div().W(el.Dp(0.5)).H(el.Dp(18)).Bg(s.controlColors().divider).NoShrink()
	}
	zoomCard := el.Div().Rounded(14).Bg(s.controlColors().tile).P(10).Gap(8).Child(
		el.Div().Row().Items(el.Center).Child(
			el.Text("Magnification").TextSize(11.5).Medium().TextColor(s.controlColors().muted).Grow(),
			connectionValue(fmt.Sprintf("%.0f%%", percentage)).TextSize(13).Bold().TextColor(s.controlColors().ink),
		),
		el.Div().Rounded(10).Bg(s.controlColors().track).P(2).Row().Items(el.Center).Gap(2).Child(
			stepBtn("zoom-out", "Zoom out", "−", 17, zoom <= 0.5, true, false, func() { s.screen.setZoom(zoom - 0.25) }),
			vSep(),
			stepBtn("zoom-in", "Zoom in", "+", 17, zoom >= 4, true, false, func() { s.screen.setZoom(zoom + 0.25) }),
			vSep(),
			stepBtn("zoom-reset", "Reset zoom", "Reset", 12, zoom == 1, false, true, func() { s.screen.setZoom(1) }),
		),
	)
	var scalingCard el.Element
	if s.screen.onCanvas != nil {
		scalingCard = el.Div().Rounded(14).Bg(s.controlColors().tile).P(10).Gap(4).Child(
			el.Div().Row().Items(el.Center).Child(
				el.Text("Scaling").TextSize(11.5).Medium().TextColor(s.controlColors().muted).Grow(),
				el.Div().Px(8).Py(2).Rounded(8).Bg(color.NRGBA{R: 10, G: 132, B: 255, A: 45}).Child(
					el.Text("Adaptive").TextSize(11).Medium().TextColor(colAccent),
				),
			),
			el.Text("Resolution adapts automatically. Zoom adjusts magnification.").TextSize(11).TextColor(s.controlColors().muted).LineHeight(1.35),
		)
	} else {
		scalingCard = el.Div().Rounded(14).Bg(s.controlColors().tile).P(10).Child(
			s.displaySegmented("zoom-scaling-", "Scaling", "Instant",
				[][2]string{{"0", "Fit"}, {"1", "Fill"}, {"2", "Actual Size"}},
				fmt.Sprint(s.screen.viewMode), false, func(value string) {
					mode := displayFit
					if value == "1" {
						mode = displayFill
					} else if value == "2" {
						mode = displayPixels
					}
					s.screen.setDisplayMode(mode)
				}),
		)
	}
	return s.toolPanel(cx, "Zoom panel", "Zoom").Child(zoomCard, scalingCard)
}

// pinnedInfoHUD renders a compact, translucent live telemetry card that stays
// visible while the user interacts with the remote desktop.
func (s *sessionView) pinnedInfoHUD(cx *el.Context) el.Element {
	s.sampleConnectionStats(time.Now())
	cx.Poll(&s.bitrate, time.Second, func() bool {
		changed := s.sampleRates(time.Now())
		statsChanged := s.sampleConnectionStats(time.Now())
		return changed || statsChanged || s.conn.Proto == connection.ProtocolRDP
	})
	d := s.connectionDetails(s.infoStats)
	title := d.encoding
	if title == "" || title == "Unknown" {
		title = d.protocol
	}
	metric := func(label, value string) el.Element {
		return el.Div().Gap(1).Child(
			el.Text(label).TextSize(9.5).TextColor(colChromeDim),
			connectionValue(value).TextSize(11.5).Bold().TextColor(colOnChrome).MaxLines(1),
		)
	}
	metricsRow := el.Div().Row().Gap(12).Child(
		metric("FPS", s.frameRateDescription()),
		metric("BITRATE", formatBitrate(s.bitrate)),
	)
	if d.frameLatency != "" && d.frameLatency != "Unavailable" {
		metricsRow.Child(metric("LATENCY", d.frameLatency))
	}
	sub := d.protocol + " · " + d.transport
	if s.size.X > 0 && s.size.Y > 0 {
		sub = fmt.Sprintf("%d×%d · %s", s.size.X, s.size.Y, sub)
	}
	closeBtn := control().ID("pinned-info-close").Name("Unpin connection info").Size(el.Dp(24)).Rounded(12).
		Bg(color.NRGBA{R: 255, G: 255, B: 255, A: 20}).Center().CursorPointer().
		OnClick(func() { s.infoPinned = false }).
		Child(icon(cx, "close", 11, colOnChrome))
	card := el.Div().ID("pinned-info-hud").Name("Pinned connection info").Rounded(16).Px(10).Py(8).Gap(6).TextColor(colOnChrome).Child(
		el.Div().Row().Items(el.Center).Gap(6).Child(
			el.Div().Size(el.Dp(6)).Rounded(3).Bg(colOnline),
			el.Text(title).TextSize(11.5).Bold().TextColor(colOnChrome).Grow().MaxLines(1),
			closeBtn,
		),
		metricsRow,
		connectionValue(sub).TextSize(10).TextColor(colChromeDim).MaxLines(1),
	)
	if nativeGlassActive() {
		surfaceGlass(card, color.NRGBA{R: 22, G: 24, B: 30, A: 145})
	} else {
		card.Bg(color.NRGBA{R: 22, G: 24, B: 30, A: 210}).Border(0.5, color.NRGBA{R: 255, G: 255, B: 255, A: 30})
	}
	// The card sizes itself to live metrics. Keep its last measurement while
	// Control Center hides it so reopening doesn't flash an offscreen position.
	if w, h := cx.LastSize("pinned-info-hud"); w > 0 && h > 0 {
		s.infoHUDSize = f32.Pt(w, h)
	}
	width, height := s.fabViewport(cx, true)
	lo := f32.Pt(12, s.floatingChromeInset())
	at := lo
	if !s.a.desktop {
		lo.X += s.a.safeLeft
		width -= s.a.safeRight
		at = f32.Pt(lo.X, s.a.safeTop+62)
		if !s.keyBarVisible() || len(s.a.allSessions()) > 1 {
			height -= sessionPagerInset + sessionPagerHeight
		}
	}
	if s.infoHUD.placed {
		at = s.infoHUD.pos
	}
	hi := f32.Pt(max(lo.X, width-12-s.infoHUDSize.X), max(lo.Y, height-12-s.infoHUDSize.Y))
	at = clampFab(at, lo, hi)
	return el.Div().Absolute().Top(at.Y).Left(at.X).MaxW(el.Dp(max(0, width-12-lo.X))).
		Focusable(false).OnClick(func() {}).DragAccept(acceptToolbarDrag).
		OnDrag(s.dragFloating(&s.infoHUD, at, lo, hi, false)).Child(card)
}

// Popovers share the same usable space as the toolbar and information card.
func (s *sessionView) panelHeight(cx *el.Context) float32 {
	_, height := cx.ViewportSize()
	return max(0, min(sessionPanelMaxHeight, height-100, s.toolbarSpace(cx).Y))
}

// Share the compact label/value layout across desktop and touch panels.
func connectionInfoRow(field connectionInfoField) el.Element {
	return el.Div().Name(field.name).Row().Gap(8).Child(
		el.Div().W(el.Dp(96)).NoShrink().Child(el.Text(field.label).TextSize(11).TextColor(colChromeDim)),
		el.Text(field.value).Grow().TextSize(12),
	)
}

func (s *sessionView) hasMobileMicrophone() bool {
	return !s.a.desktop && session.SupportsMicrophoneCapture() && (s.conn.Proto == connection.ProtocolMac || s.conn.Proto == connection.ProtocolVNC)
}

func (s *sessionView) microphoneAction() (label string, active bool, click func()) {
	client := s.client
	route, active := client.MicrophoneStatus()
	if active {
		return "Stop sharing microphone", true, client.StopMicrophone
	}
	if s.conn.Proto == connection.ProtocolMac && s.conn.VoiceShortcut != "" {
		shortcut, err := connection.ParseInputSwitchShortcut(s.conn.VoiceShortcut)
		if err != nil || client == nil || s.screen == nil || s.screen.input == nil {
			return "Voice shortcut unavailable", false, nil
		}
		return "Remote voice input: " + inputSwitchLabel(s.conn.Proto, shortcut), false, func() { s.screen.switchInput(shortcut) }
	}
	if route == session.MicrophoneUnavailable {
		return "Microphone unavailable", false, nil
	}
	label = "Share microphone"
	if route == session.MicrophoneSSH {
		label = "Share microphone via SSH"
	}
	return label, false, func() {
		client.StartMicrophone(route, func(err error) {
			core.Update(func() {
				if s.a.sess == s && s.client == client {
					if s.panel == "input" {
						s.panel = ""
					}
					s.notice = "Microphone: " + err.Error()
				}
			})
		})
	}
}
