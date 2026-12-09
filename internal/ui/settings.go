package ui

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/motion"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

type settings struct {
	a                *App
	prefs            store.Preferences
	clip             *kit.SwitchView
	err              string
	subpage          string // "", "terminal", "display", "network"
	privacy          bool
	keyboard         bool
	keyboardProfile  string
	keyboardLayer    string
	keyboardSelected string
	keyboardReveal   bool
	keyboardAddCat   string
	keyboardDrag     int
	keyboardDragging bool
	keyboardTarget   int
	previewDock      *sessionView
	swipeBackTag     byte
	swipeBackActive  bool
	swipeBackID      pointer.ID
	swipeBackStart   f32.Point
	sheetDragY       float32
	sheetDragStartY  float32
	sheetDragging    bool
	sheetMotion      motion.Value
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
	compact := width < 600
	w, h, radius := min(680, width-40), min(880, height-48), float32(26)
	if compact {
		w, h, radius = width, max(240, height-(s.a.safeTop+14)), 26
	}
	var offsetY float32
	if s.sheetDragging {
		s.sheetMotion.Set(max(0, s.sheetDragY))
		offsetY = max(0, s.sheetDragY)
	} else {
		offsetY = max(0, s.sheetMotion.To(cx, 0, motion.Tween(220*time.Millisecond, motion.EaseOut)))
	}

	// Attach pull-down-to-dismiss to the entire top handle + header bar (~66dp tall)
	// so dragging anywhere on the top bar or grabber smoothly tracks 1:1 with the finger.
	topHandle := el.Div().NoShrink().
		DragAccept(func(dx, dy float32) bool { return dy > 0 && math.Abs(float64(dy)) > math.Abs(float64(dx)) }).
		OnDrag(func(ev el.DragEvent) {
			switch ev.Kind {
			case el.DragStart:
				s.sheetDragging = true
				s.sheetDragStartY = ev.Y
				s.sheetDragY = max(0, s.sheetMotion.Get())
			case el.DragMove:
				if s.sheetDragging {
					// ev.Y is in topHandle's local coordinates, which move with card.Translate(0, offsetY).
					// Accumulating (ev.Y - sheetDragStartY) tracks the finger 1:1 without oscillation.
					s.sheetDragY = max(0, s.sheetDragY+(ev.Y-s.sheetDragStartY))
				}
			case el.DragEnd:
				dismiss := s.sheetDragging && !ev.Canceled && s.sheetDragY > 80
				s.sheetDragging = false
				s.sheetDragY = 0
				if dismiss {
					s.a.closeSettings()
				}
			}
		}).Child(
		el.Div().Pt(10).Pb(4).Center().Child(el.Div().W(el.Dp(36)).H(el.Dp(5)).Rounded(3).Bg(colLine)),
		header,
	)

	card := el.Div().Name(name).W(el.Dp(w)).H(el.Dp(h)).Bg(colEditor).TextColor(colInk).Translate(0, offsetY)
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
		// Pin the sheet to the bottom edge so the top 20dp peeks behind the modal scrim.
		return el.Div().W(el.Dp(width)).H(el.Dp(height)).Child(
			control().Name("Dismiss sheet").Grow().OnClick(s.a.closeSettings),
			card,
		)
	}
	return card
}

func (settings *settings) persistNow() {
	settings.prefs.Clipboard = settings.clip.Value()
	if err := settings.a.store.SetPreferences(settings.prefs); err != nil {
		settings.err = "Couldn't save your settings: " + err.Error()
		return
	}
	settings.err = ""
}

// sheetNavHeader renders the Apple Store / iOS 26 sheet navigation bar:
// circular white/glass back or close button on left, centered bold title.
func (settings *settings) sheetNavHeader(cx *el.Context, name, title string, backFn func()) el.Element {
	glyph, btnName, btnID := "close", "Close settings", "close-settings"
	onTap := settings.a.closeSettings
	if backFn != nil {
		glyph, btnName, btnID = "hide-toolbar-left", "Back to Settings", "settings-back"
		onTap = backFn
	}
	leftBtn := regularGlass(control().ID(btnID).Name(btnName).Size(el.Dp(38)).NoShrink().Rounded(19)).
		Center().CursorPointer().OnClick(onTap).Child(icon(cx, glyph, 17, colInk))
	return el.Div().Name(name).NoShrink().Px(18).Pt(8).Pb(12).Row().Items(el.Center).Child(
		leftBtn,
		el.Div().Grow().Center().Child(el.Text(title).TextSize(17).Bold().MaxLines(1)),
		el.Div().Size(el.Dp(38)).NoShrink(),
	)
}

func (settings *settings) header(cx *el.Context, name, title string) el.Element {
	return settings.sheetNavHeader(cx, name, title, nil)
}

func settingsCard(rows ...el.Element) el.Element {
	box := el.Div().Rounded(22).Bg(colSurface)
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
		col.Child(el.Text(footer).TextSize(12).TextColor(colMuted).LineHeight(1.4).Px(18))
	}
	return col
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

func (settings *settings) aboutSection() el.Element {
	rows := []el.Element{
		formRow("Version", el.Text(mirage.Version()).ID("about-version").TextSize(14).Mono().TextColor(colMuted)),
	}
	if built := mirage.BuiltAt(); built != "" {
		rows = append(rows, formRow("Built", el.Text(built).ID("about-built").TextSize(14).Mono().TextColor(colMuted)))
	}
	if installed := mirage.InstalledAt(); installed != "" {
		rows = append(rows, formRow("Installed", el.Text(installed).ID("about-installed").TextSize(14).Mono().TextColor(colMuted)))
	}
	return formGroup("About", rows...)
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
	return el.Div().Row().Items(el.Center).MinH(el.Dp(54)).Px(18).Gap(8).Child(
		el.Text("Appearance").TextSize(16).Grow(),
		choices,
	)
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
	}

	settings.clip.OnChange(func(bool) { settings.persistNow() })
	clipboardRow := el.Div().Px(18).Py(14).Gap(8).Child(
		el.Div().Row().Items(el.Center).Gap(12).Child(
			el.Text("Share Clipboard").TextSize(16).Medium().Grow(),
			settings.clip.Render(cx),
		),
		el.Text("Automatically sync copied text and images between this device and remote computers.").TextSize(13).TextColor(colMuted).LineHeight(1.4),
	)

	aboutRows := []el.Element{
		el.Div().Row().Items(el.Center).MinH(el.Dp(54)).Px(18).Child(
			el.Text("Version").TextSize(16).Grow(),
			el.Text(mirage.Version()).ID("about-version").TextSize(14).Mono().TextColor(colMuted),
		),
		settingsNavRow(cx, "Privacy Policy", "Privacy Policy", "", func() { settings.privacy = true }),
	}

	body := el.Div().ID("settings-content").Name("Settings content").H(el.Dp(0)).Grow().ScrollY().Px(18).Pt(6).Pb(28 + settings.a.safeBottom).Gap(22).Child(
		settingsSection("", "Customize Mirage’s theme, SSH terminal appearance, and on-screen keyboard layout.",
			settings.appearanceRow(),
			settingsNavRow(cx, "SSH Terminal", "SSH Terminal", settings.terminalSummary(), func() { settings.subpage = "terminal" }),
			settingsNavRow(cx, "Keyboard Layout", "Keyboard Layout", "", func() { settings.keyboard = true }),
		),
		settingsSection("Connections", "Default streaming quality and clipboard behavior for new connections.",
			settingsNavRow(cx, "Display & Quality", "Display & Quality", settings.qualitySummary(), func() { settings.subpage = "display" }),
			clipboardRow,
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
	body := el.Div().ID("settings-content").Name("Settings content").H(el.Dp(0)).Grow().ScrollY().Px(18).Pt(6).Pb(28 + settings.a.safeBottom).Gap(20).Child(content...)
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
		settings.terminalAppearance(),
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
