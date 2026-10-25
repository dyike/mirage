package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

type settings struct {
	a       *App
	prefs   store.Preferences
	clip    *kit.SwitchView
	err     string
	privacy bool
}

func (a *App) openSettings() {
	prefs := a.store.Preferences()
	if prefs.Quality == "" {
		prefs.Quality = connection.QualityAuto
	}
	a.settings = &settings{a: a, prefs: prefs, clip: kit.Switch("", prefs.Clipboard).Color(colOnline).FocusRing(false)}
}

func (settings *settings) Render(cx *el.Context) el.Element {
	if settings.privacy {
		return settings.privacyPage(cx)
	}
	width, height := cx.ViewportSize()
	form := &editor{a: settings.a, c: connection.Profile{Quality: settings.prefs.Quality}}
	defaults := []el.Element{settings.quality()}
	if settings.prefs.Quality == connection.QualityAuto {
		defaults = append(defaults, el.Div().P(16).Child(videoPresetPicker("default-video-", settings.prefs.VideoPreset, false, false, func(value string) { settings.prefs.VideoPreset = value })))
	}
	defaults = append(defaults, form.row("Share clipboard", settings.clip.Render(cx)))
	body := el.Div().ID("settings-content").Name("Settings content").H(el.Dp(0)).Grow().ScrollY().Px(24).Pb(16).Gap(22).Child(
		form.group("New Connection Defaults", defaults...),
		settings.wireguard(cx),
		el.Div().Gap(8).Child(el.Text("Supported Connections").TextSize(13).TextColor(colMuted), el.Text("Mac Screen Sharing · VNC · Windows Remote Desktop").TextSize(15)),
		el.Div().Gap(8).Child(el.Text("Local Storage").TextSize(13).TextColor(colMuted), el.Text(settings.a.store.Directory()).TextSize(12).Mono(), el.Text("Connections are stored on this device. Enable Remember password to save passwords securely on this device.").TextSize(13).TextColor(colMuted)),
		kit.Button("Privacy Policy", func() { settings.privacy = true }).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx),
		el.Text(settings.err).TextSize(13),
	)
	w, h, radius := min(580, width-32), min(760, height-32), float32(16)
	if width < 600 {
		w, h, radius = width, height, 0
	}
	return el.Div().Name("Settings page").W(el.Dp(w)).H(el.Dp(h)).Rounded(radius).Bg(colGround).TextColor(colInk).Child(
		el.Div().Name("Settings header").NoShrink().P(24).Pb(18).Child(el.Text("Settings").TextSize(20).Bold()),
		body,
		el.Div().Name("Settings actions").NoShrink().Px(24).Pt(12).Pb(24).Row().Justify(el.End).Gap(10).Child(
			kit.Button("Cancel", func() { settings.a.settings = nil }).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx),
			kit.Button("Save", func() {
				settings.prefs.Clipboard = settings.clip.Value()
				if err := settings.a.store.SetPreferences(settings.prefs); err != nil {
					settings.err = "Couldn't save your settings: " + err.Error()
					return
				}
				settings.a.settings = nil
			}).Appearance(quietButtonAppearance).Render(cx),
		),
	)
}

func (settings *settings) quality() el.Element {
	row := el.Div().Row().MinH(el.Dp(50)).Px(16).Child(el.Text("Quality").TextSize(16).Grow())
	for _, choice := range []struct{ id, label string }{{connection.QualityAuto, "Auto"}, {connection.QualitySmooth, "Fast"}, {connection.QualityClear, "Lossless"}} {
		button := control().ID("default-quality-" + choice.id).H(el.Dp(40)).Px(12).Rounded(8).Center().CursorPointer().Name(choice.label).Selected(settings.prefs.Quality == choice.id).OnClick(func() { settings.prefs.Quality = choice.id }).Child(el.Text(choice.label).TextSize(14))
		if settings.prefs.Quality == choice.id {
			button.Bg(colField)
		}
		row.Child(button)
	}
	return row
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
			}).Appearance(quietButtonAppearance).Render(cx),
		),
	)
}
