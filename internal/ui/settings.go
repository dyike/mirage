package ui

import (
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"reflect"
	"slices"

	"github.com/dyike/mirage"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

type settings struct {
	a                *App
	prefs            store.Preferences
	clip             *kit.SwitchView
	err              string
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

func (settings *settings) header(cx *el.Context, name, title string) el.Element {
	header := el.Div().Name(name).NoShrink().P(24).Pb(18).Row().Items(el.Center).Child(el.Text(title).TextSize(20).Bold().Grow())
	if name == "Settings header" {
		header.Child(el.Text("Mirage "+mirage.Version()).ID("app-version").TextSize(12).TextColor(colMuted).Mr(8))
	}
	if settings.a.desktop {
		header.Child(control().ID("close-settings").Name("Close settings").Size(el.Dp(32)).Rounded(8).Center().CursorPointer().
			OnClick(settings.a.closeSettings).Child(icon(cx, "close", 18, colInk)))
	}
	return header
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

func (settings *settings) appearanceSection() el.Element {
	current := settings.prefs.Appearance
	if current != "dark" {
		current = "light"
	}
	setAppearancePref := func(id string) {
		settings.prefs.Appearance = id
		applyTheme(id == "dark")
		saved := settings.a.store.Preferences()
		saved.Appearance = id
		if err := settings.a.store.SetPreferences(saved); err != nil {
			settings.err = "Couldn't save your appearance preference: " + err.Error()
		}
	}
	choices := el.Div().Name("Appearance theme").Row().Gap(6)
	for _, choice := range []struct{ id, label string }{{"light", "Light"}, {"dark", "Dark"}} {
		on := current == choice.id
		button := choiceControl(on, false).ID("settings-appearance-" + choice.id).H(el.Dp(36)).MinW(el.Dp(56)).Px(12).Rounded(18).Center().CursorPointer().
			Name(choice.label + " appearance").OnClick(func() {
			setAppearancePref(choice.id)
		}).Child(el.Text(choice.label).TextSize(14))
		choices.Child(button)
	}
	return formGroup("Appearance", formRow("Theme", choices))
}

func (settings *settings) Render(cx *el.Context) el.Element {
	if settings.keyboard {
		return settings.keyboardPage(cx)
	}
	if settings.privacy {
		return settings.privacyPage(cx)
	}
	width, height := cx.ViewportSize()
	defaults := []el.Element{settings.quality()}
	if settings.prefs.Quality == connection.QualityAuto {
		defaults = append(defaults, el.Div().P(16).Child(videoPresetPicker("default-video-", settings.prefs.VideoPreset, false, false, func(value string) { settings.prefs.VideoPreset = value })))
	}
	defaults = append(defaults, formRow("Share clipboard", settings.clip.Render(cx)))
	body := el.Div().ID("settings-content").Name("Settings content").H(el.Dp(0)).Grow().ScrollY().Px(24).Pb(16).Gap(22).Child(
		settings.appearanceSection(),
		settings.terminalAppearance(),
		formGroup("Keyboard", control().Name("Keyboard Layout").Row().Items(el.Center).MinH(el.Dp(54)).Px(16).Gap(12).
			OnClick(func() { settings.keyboard = true }).Child(
			el.Text("Keyboard Layout").TextSize(16).Grow(), icon(cx, "hide-toolbar-right", 16, colMuted),
		)),
		formGroup("New Connection Defaults", defaults...),
		settings.wireguard(cx),
		settings.aboutSection(),
		el.Div().Row().Items(el.Center).Child(
			kit.Button("Privacy Policy", func() { settings.privacy = true }).Variant(kit.ButtonGlass).Appearance(quietButtonAppearance).Render(cx),
		),
		el.Text(settings.err).TextSize(13),
	)
	w, h, radius := min(580, width-32), min(760, height-32), float32(16)
	if width < 600 {
		w, h, radius = width, height, 0
	}
	return el.Div().Name("Settings page").W(el.Dp(w)).H(el.Dp(h)).Rounded(radius).Bg(colGround).TextColor(colInk).Child(
		settings.header(cx, "Settings header", "Settings"),
		body,
		el.Div().Name("Settings actions").NoShrink().Px(24).Pt(12).Pb(24).Row().Justify(el.End).Gap(10).Child(
			kit.Button("Cancel", settings.a.closeSettings).Variant(kit.ButtonGlass).Appearance(quietButtonAppearance).Render(cx),
			kit.Button("Save", settings.save).Variant(kit.ButtonGlass).GlassTint(colAccent).Appearance(quietButtonAppearance).Render(cx),
		),
	)
}

func (settings *settings) quality() el.Element {
	opts := []struct{ id, label string }{
		{connection.QualityAuto, "Auto"},
		{connection.QualitySmooth, "Fast"},
		{connection.QualityClear, "Lossless"},
	}
	choices := el.Div().Row().Gap(4)
	for _, choice := range opts {
		button := choiceControl(settings.prefs.Quality == choice.id, false).ID("default-quality-" + choice.id).H(el.Dp(36)).Px(12).Rounded(18).Center().CursorPointer().Name(choice.label).OnClick(func() { settings.prefs.Quality = choice.id }).Child(el.Text(choice.label).TextSize(14))
		choices.Child(button)
	}
	return el.Div().Row().Items(el.Center).MinH(el.Dp(50)).Px(16).Gap(4).Child(el.Text("Quality").TextSize(16).Grow(), choices)
}

func (a *App) deleteDialog(cx *el.Context) el.Element {
	width, _ := cx.ViewportSize()
	profile := *a.deleting
	return el.Div().W(el.Dp(min(400, width-32))).P(24).Gap(18).Rounded(16).Bg(colSurface).TextColor(colInk).Child(
		el.Text("Delete Connection?").TextSize(20).Bold(),
		el.Text("Remove “"+profile.Title()+"” and its preview from Mirage? The remote computer won't be affected.").TextSize(15),
		el.Div().Row().Justify(el.End).Gap(10).Child(
			kit.Button("Cancel", func() { a.deleting = nil }).Variant(kit.ButtonGlass).Appearance(quietButtonAppearance).Render(cx),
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
			}).Variant(kit.ButtonGlass).GlassTint(theme.RGB(0xFF3B30)).Appearance(quietButtonAppearance).Render(cx),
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
