package ui

import (
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/mobilebackground"
	"github.com/dyike/mirage/internal/skydive"
	"github.com/dyike/mirage/internal/store"
)

type settings struct {
	sky              skydive.Config
	skyError         string
	a                *App
	prefs            store.Preferences
	clip             *kit.SwitchView
	autoPiP          *kit.SwitchView
	cursorBlink      *kit.SwitchView
	terminalPreview  *terminalView
	err              string
	subpage          string // "", "terminal", "display", "network"
	privacy          bool
	keyboard         bool
	keyboardProfile  string
	keyboardLayer    string
	keyboardSelected string
	keyboardAddCat   string
	keyboardEditing  bool
	keyboardOptions  bool
	keyboardAdding   bool
	keyboardDrag     int
	keyboardDragging bool
	keyboardTarget   int
	previewDock      *sessionView
	swipeBackTag     byte
	swipeBackActive  bool
	swipeBackID      pointer.ID
	swipeBackStart   f32.Point
	sheetDismissing  bool
}

func (a *App) openSettings() {
	if a.desktop && a.keyboardCapture != nil {
		a.keyboardCapture(false)
	}
	prefs := a.store.Preferences()
	if prefs.Quality == "" {
		prefs.Quality = connection.QualityAuto
	}
	profile := "desktop"
	legacyShared := prefs.KeyboardCustom && prefs.KeyboardLayoutVersion == 1 && !prefs.SSHKeyboardCustom
	if a.sess != nil && a.sess.conn.Proto == connection.ProtocolSSH && !legacyShared {
		profile = "ssh"
	}
	a.settings = &settings{
		a:               a,
		prefs:           prefs,
		clip:            kit.Switch("", prefs.Clipboard).Color(colOnline).FocusRing(false),
		autoPiP:         kit.Switch("", !prefs.DisablePiP).Color(colOnline).FocusRing(false),
		cursorBlink:     kit.Switch("", !prefs.TerminalCursorSteady).Color(colOnline).FocusRing(false),
		keyboardProfile: profile,
	}
}

func (a *App) closeSettings() {
	a.settings = nil
	if a.desktop && a.sess != nil && !a.sess.connecting {
		if a.sess.terminalView != nil {
			a.sess.terminalView.focusRequested = true
		} else {
			a.sess.screen.focusKeyboard()
		}
	}
}

// sheetFrame wraps Settings and its subpages in a native Apple Page Sheet:
//   - iPhone (width < 600): bottom-anchored rounded-26 sheet with a 28dp dimmed
//     top peek, centered 36x5dp grabber pill, smooth slide-up entrance, and
//     pull-down-to-dismiss gesture.
//   - iPad / desktop (width >= 600): centered rounded-24 page sheet with grabber
//     and slide-up presentation.
func (s *settings) sheetFrame(cx *el.Context, name string, header el.Element, body ...el.Element) el.Element {
	width, height := cx.ViewportSize()
	compact := s.a.isPhoneLayout(width, height)
	w, h, radius := min(680, width-40), min(880, height-48), float32(26)
	if compact {
		w, h, radius = width, max(240, height-(s.a.safeTop+14)), 26
	}
	topHandle := el.Div().NoShrink().Child(
		el.Div().Pt(10).Pb(4).Center().Child(el.Div().W(el.Dp(36)).H(el.Dp(5)).Rounded(3).Bg(colLine)),
		header,
	)

	dismissY := max(h, 320)
	card := el.Div().ID("settings-sheet").Name(name).W(el.Dp(w)).H(el.Dp(h)).Bg(colEditor).TextColor(colInk).
		Draggable(el.DragOptions{
			Axis:      el.DragVertical,
			Bounds:    &el.DragBounds{MinY: 0, MaxY: dismissY},
			Snap:      []el.DragPoint{{Y: 0}, {Y: dismissY}},
			Elastic:   0.08,
			Momentum:  true,
			Animation: el.Spring(380, 34),
			OnRelease: func(target el.DragPoint) {
				if target.Y > 0 {
					s.sheetDismissing = true
				}
			},
		})
	if s.sheetDismissing {
		cx.After(s, 200*time.Millisecond, s.a.closeSettings)
	}
	if compact {
		card.RoundedCorners(radius, radius, 0, 0)
	} else {
		card.Rounded(radius).Shadow(theme.ElevationLg)
		if activeDarkTheme {
			card.Border(1, colDivider)
		}
	}
	card.Child(topHandle)
	card.Child(body...)

	if compact {
		return el.Div().W(el.Dp(width)).H(el.Dp(height)).Child(
			control().Name("Dismiss sheet").Grow().OnClick(s.a.closeSettings),
			card,
		)
	}
	return card
}

func (settings *settings) persistNow() {
	settings.prefs.Clipboard = settings.clip.Value()
	if settings.autoPiP != nil {
		enabled := settings.autoPiP.Value()
		settings.prefs.DisablePiP = !enabled
		mobilebackground.SetAutoPictureInPicture(enabled)
		if !enabled {
			mobilebackground.StopPictureInPicture()
		}
	}
	if err := settings.a.store.SetPreferences(settings.prefs); err != nil {
		settings.err = "Couldn't save your settings: " + err.Error()
		return
	}
	settings.err = ""
}

// sheetNavHeader renders the Apple Store / iOS 26 sheet navigation bar:
// circular white/glass back or close button on left, centered bold title.
func (settings *settings) sheetNavHeader(cx *el.Context, name, title string, backFn func()) el.Element {
	glyph, btnName, btnID, iconSize := "close", "Close settings", "close-settings", float32(18)
	onTap := settings.a.closeSettings
	if backFn != nil {
		glyph, btnName, btnID, iconSize = "hide-toolbar-left", "Back to Settings", "settings-back", 20
		onTap = backFn
	}
	leftBtn := regularGlass(control().ID(btnID).Name(btnName).Size(el.Dp(40)).NoShrink().Rounded(20)).
		Center().CursorPointer().OnClick(onTap).Child(iconBold(cx, glyph, iconSize, colInk))
	return el.Div().Name(name).NoShrink().Px(16).Pt(8).Pb(12).Row().Items(el.Center).Child(
		leftBtn,
		el.Div().Grow().Center().Child(el.Text(title).TextSize(17).Bold().MaxLines(1)),
		el.Div().Size(el.Dp(40)).NoShrink(),
	)
}

func (settings *settings) header(cx *el.Context, name, title string) el.Element {
	return settings.sheetNavHeader(cx, name, title, nil)
}

func settingsCard(rows ...el.Element) el.Element {
	box := el.Div().Rounded(18).Bg(colSurface)
	if activeDarkTheme {
		box.Border(1, colDivider)
	}
	for i, r := range rows {
		if i > 0 {
			box.Child(el.Div().H(el.Dp(1)).Ml(18).Bg(colDivider))
		}
		box.Child(r)
	}
	return box
}

func settingsSection(title, footer string, rows ...el.Element) el.Element {
	col := el.Div().Gap(8)
	if title != "" {
		col.Child(el.Text(title).TextSize(14).Medium().TextColor(colMuted).Pl(18))
	}
	col.Child(settingsCard(rows...))
	if footer != "" {
		col.Child(el.Text(footer).TextSize(13).TextColor(colMuted).LineHeight(1.4).Px(18))
	}
	return col
}

func settingsControlRow(label string, value el.Element) el.Element {
	return el.Div().Row().Items(el.Center).MinH(el.Dp(54)).Px(18).Gap(8).Child(
		el.Text(label).TextSize(16).Grow(), value,
	)
}

func settingsNavRow(cx *el.Context, name, label, value string, fn func()) el.Element {
	row := control().Name(name).Row().Items(el.Center).MinH(el.Dp(54)).Px(18).Gap(10).CursorPointer().OnClick(fn).Child(
		el.Text(label).TextSize(16).Grow(),
	)
	if value != "" {
		row.Child(el.Text(value).TextSize(14).TextColor(colMuted).MaxLines(1))
	}
	row.Child(icon(cx, "hide-toolbar-right", 16, colMuted))
	return row
}

func (settings *settings) appearanceRow() el.Element {
	current := settings.prefs.Appearance
	if current != "dark" {
		current = "light"
	}
	setAppearancePref := func(id string) {
		settings.prefs.Appearance = id
		applyTheme(id == "dark")
		settings.persistNow()
	}
	choices := segmentedTrack().Name("Appearance theme")
	for _, choice := range []struct{ id, label string }{{"light", "Light"}, {"dark", "Dark"}} {
		on := current == choice.id
		button := segmentControl(on).ID("settings-appearance-" + choice.id).MinW(el.Dp(60)).
			Name(choice.label + " appearance").OnClick(func() {
			setAppearancePref(choice.id)
		}).Child(el.Text(choice.label).TextSize(13).Medium())
		choices.Child(button)
	}
	return settingsControlRow("Appearance", choices)
}

func (settings *settings) terminalSummary() string {
	size := settings.prefs.TerminalFontSize
	if size < minTerminalFontSize || size > maxTerminalFontSize {
		size = defaultTerminalFontSize
	}
	themeName := "Dark"
	if settings.prefs.TerminalTheme == "light" {
		themeName = "Light"
	}
	return fmt.Sprintf("%d px · %s", size, themeName)
}

func (settings *settings) qualitySummary() string {
	switch settings.prefs.Quality {
	case connection.QualitySmooth:
		return "Fast"
	case connection.QualityClear:
		return "Lossless"
	default:
		return "Auto"
	}
}

func (settings *settings) tunnelSummaryLabel() string {
	if settings.prefs.DefaultTunnel == "" {
		return "Direct"
	}
	for _, t := range settings.a.store.Tunnels() {
		if t.ID == settings.prefs.DefaultTunnel && t.Name != "" {
			return t.Name
		}
	}
	return "WireGuard"
}

func (settings *settings) Render(cx *el.Context) el.Element {
	if settings.keyboard {
		return settings.keyboardPage(cx)
	}
	if settings.privacy {
		return settings.privacyPage(cx)
	}
	switch settings.subpage {
	case "terminal":
		return settings.terminalSubpage(cx)
	case "display":
		return settings.displaySubpage(cx)
	case "network":
		return settings.networkSubpage(cx)
	case "skydive":
		return settings.skydiveSubpage(cx)
	}

	settings.clip.OnChange(func(bool) { settings.persistNow() })
	clipboardRow := el.Div().Px(18).Py(14).Gap(8).Child(
		el.Div().Row().Items(el.Center).Gap(12).Child(
			el.Text("Share Clipboard").TextSize(16).Medium().Grow(),
			settings.clip.Render(cx),
		),
		el.Text("Automatically sync copied text and images between this device and remote computers.").TextSize(13).TextColor(colMuted).LineHeight(1.4),
	)

	connectionRows := []el.Element{
		settingsNavRow(cx, "Display & Quality", "Display & Quality", settings.qualitySummary(), func() { settings.subpage = "display" }),
		clipboardRow,
	}
	if settings.a.desktop && runtime.GOOS == "linux" {
		connectionRows = append(connectionRows, settingsNavRow(cx, "Skydive", "Skydive", "", settings.openSkydive))
	}
	if !settings.a.desktop && settings.a.enterPiP != nil {
		settings.autoPiP.OnChange(func(bool) { settings.persistNow() })
		pipRow := el.Div().Px(18).Py(14).Gap(8).Child(
			el.Div().Row().Items(el.Center).Gap(12).Child(
				el.Text("Picture-in-Picture").TextSize(16).Medium().Grow(),
				settings.autoPiP.Render(cx),
			),
			el.Text("Allow floating active remote desktops in a PiP window and auto-float when switching apps.").TextSize(13).TextColor(colMuted).LineHeight(1.4),
		)
		connectionRows = append(connectionRows, pipRow)
	}

	aboutRows := []el.Element{
		el.Div().Row().Items(el.Center).MinH(el.Dp(54)).Px(18).Child(
			el.Text("Version").TextSize(16).Grow(),
			el.Text(mirage.Version()).ID("about-version").TextSize(14).Mono().TextColor(colMuted),
		),
		settingsNavRow(cx, "Privacy Policy", "Privacy Policy", "", func() { settings.privacy = true }),
	}

	if settings.a.sess == nil {
		aboutRows = append(aboutRows, settingsNavRow(cx, "Welcome to Mirage", "Welcome to Mirage", "", func() {
			settings.a.closeSettings()
			settings.a.welcome = true
		}))
	}
	body := el.Div().ID("settings-content").Name("Settings content").H(el.Dp(0)).Grow().ScrollY().Pl(18+settings.a.safeLeft).Pr(18+settings.a.safeRight).Pt(6).Pb(28+settings.a.safeBottom).Gap(22).Child(
		settingsSection("", "",
			settings.appearanceRow(),
			settingsNavRow(cx, "SSH Terminal", "SSH Terminal", settings.terminalSummary(), func() { settings.subpage = "terminal" }),
			settingsNavRow(cx, "Extra Key Bar", "Extra Key Bar", "", func() { settings.keyboard = true }),
		),
		settingsSection("Connections", "",
			connectionRows...,
		),
		settingsSection("Network", "Mirage runs its own WireGuard tunnel alongside any system VPN.",
			settingsNavRow(cx, "WireGuard", "WireGuard", settings.tunnelSummaryLabel(), func() { settings.subpage = "network" }),
		),
		settingsSection("About", "", aboutRows...),
	)
	if settings.err != "" {
		body.Child(el.Div().Px(14).Py(10).Rounded(12).Bg(colStatusBg).Child(el.Text(settings.err).TextSize(13).TextColor(colStatusInk)))
	}
	return settings.sheetFrame(cx, "Settings page",
		settings.sheetNavHeader(cx, "Settings header", "Settings", nil),
		body,
	)
}

func (settings *settings) subpageShell(cx *el.Context, name, title string, content ...el.Element) el.Element {
	back := func() { settings.subpage = "" }
	body := el.Div().ID("settings-content").Name("Settings content").H(el.Dp(0)).Grow().ScrollY().Pl(18 + settings.a.safeLeft).Pr(18 + settings.a.safeRight).Pt(6).Pb(28 + settings.a.safeBottom).Gap(20).Child(content...)
	page := settings.sheetFrame(cx, name,
		settings.sheetNavHeader(cx, name+" header", title, back),
		body,
	)
	return el.Div().Decorate(func(gtx core.C, draw func()) {
		draw()
		settings.observeEdgeSwipeBack(gtx, back)
	}).Child(page)
}

func (settings *settings) terminalSubpage(cx *el.Context) el.Element {
	return settings.subpageShell(cx, "SSH Terminal settings", "SSH Terminal",
		settings.terminalAppearance(cx),
	)
}

func (settings *settings) displaySubpage(cx *el.Context) el.Element {
	rows := []el.Element{settings.quality()}
	if settings.prefs.Quality == connection.QualityAuto {
		rows = append(rows, el.Div().P(16).Child(videoPresetPicker("default-video-", settings.prefs.VideoPreset, false, false, func(value string) {
			settings.prefs.VideoPreset = value
			settings.persistNow()
		})))
	}
	return settings.subpageShell(cx, "Display & Quality settings", "Display & Quality",
		settingsSection("Streaming", "Auto streams adaptive video; Fast prioritizes responsiveness; Lossless preserves exact pixels.", rows...),
	)
}

func (settings *settings) networkSubpage(cx *el.Context) el.Element {
	return settings.subpageShell(cx, "WireGuard settings", "WireGuard",
		settings.wireguard(cx),
	)
}

func (settings *settings) quality() el.Element {
	opts := []struct{ id, label string }{
		{connection.QualityAuto, "Auto"},
		{connection.QualitySmooth, "Fast"},
		{connection.QualityClear, "Lossless"},
	}
	choices := segmentedTrack()
	for _, choice := range opts {
		id := choice.id
		button := segmentControl(settings.prefs.Quality == id).ID("default-quality-" + id).Name(choice.label).OnClick(func() {
			settings.prefs.Quality = id
			settings.persistNow()
		}).Child(el.Text(choice.label).TextSize(13).Medium())
		choices.Child(button)
	}
	return el.Div().Row().Items(el.Center).MinH(el.Dp(54)).Px(18).Gap(4).Child(el.Text("Quality").TextSize(16).Grow(), choices)
}

func (a *App) deleteDialog(cx *el.Context) el.Element {
	width, _ := cx.ViewportSize()
	profile := *a.deleting
	return el.Div().W(el.Dp(min(400, width-32))).P(24).Gap(18).Rounded(16).Bg(colSurface).TextColor(colInk).Child(
		el.Text("Delete Connection?").TextSize(20).Bold(),
		el.Text("Remove “"+profile.Title()+"” and its preview from Mirage? The remote computer won't be affected.").TextSize(15),
		el.Div().Row().Justify(el.End).Gap(10).Child(
			kit.Button("Cancel", func() { a.deleting = nil }).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx),
			kit.Button("Delete", func() {
				if profile.Remember && a.vault != nil {
					if err := a.vault.Delete(profile.ID); err != nil {
						a.status = err.Error()
						a.deleting = nil
						return
					}
				}
				if err := a.store.Delete(profile.ID); err != nil {
					a.status = "Couldn't delete this connection: " + err.Error()
				}
				a.deleting = nil
			}).Variant(kit.ButtonDanger).Appearance(quietButtonAppearance).Render(cx),
		),
	)
}

func (s *settings) save() {
	before := s.a.store.Preferences()
	changedLayout := !slices.Equal(keyboardLayout(before), keyboardLayout(s.prefs)) ||
		!slices.Equal(sshKeyboardLayout(before), sshKeyboardLayout(s.prefs)) ||
		!reflect.DeepEqual(before.KeyboardLayers, s.prefs.KeyboardLayers)
	s.prefs.Clipboard = s.clip.Value()
	if s.autoPiP != nil {
		enabled := s.autoPiP.Value()
		s.prefs.DisablePiP = !enabled
		mobilebackground.SetAutoPictureInPicture(enabled)
		if !enabled {
			mobilebackground.StopPictureInPicture()
		}
	}
	if err := s.a.store.SetPreferences(s.prefs); err != nil {
		s.err = "Couldn't save your settings: " + err.Error()
		return
	}
	if changedLayout {
		for _, session := range s.a.allSessions() {
			if session.terminalView != nil {
				session.terminalView.resetDockModifiers()
			}
			if session.screen != nil {
				session.screen.releaseLatched()
			}
		}
	}
	s.a.closeSettings()
}
