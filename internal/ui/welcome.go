package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage"
	"github.com/dyike/mirage/internal/connection"
)

func (a *App) finishWelcome() {
	a.welcome = false
	prefs := a.store.Preferences()
	if prefs.WelcomeSeen {
		return
	}
	prefs.WelcomeSeen = true
	if err := a.store.SetPreferences(prefs); err != nil {
		a.status = "Couldn't save welcome preference: " + err.Error()
	}
}

func (a *App) welcomeNearby() {
	a.finishWelcome()
	a.lib.query = ""
	a.lib.section = "nearby"
	a.lib.setSidebarCollapsed(false)
	if a.lib.shell != nil {
		a.lib.shell.SetCollapsed(false)
	}
	a.scan()
}

func (a *App) welcomePage(cx *el.Context) el.Element {
	cx.Shortcut("esc", a.finishWelcome)
	w, h := cx.ViewportSize()
	width, height := w-a.safeLeft-a.safeRight, h-a.safeTop-a.safeBottom
	columns := 1
	if width >= 560 {
		columns = 2
	}
	compact := height < 580 || (columns == 1 && height < 740)
	logo, heading, gap := float32(88), float32(32), float32(26)
	rowPad, outerPad := float32(15), float32(20)
	if width < 380 {
		heading = 26
	}
	if compact {
		logo, heading, gap = 48, 24, 14
		rowPad, outerPad = 9, 12
	}
	bodyW := max(1, min(640, width-40))
	if columns == 1 {
		bodyW = min(bodyW, 420)
	}
	choices := el.Div().Grid(columns).Gap(12)
	for _, item := range []struct{ proto, title, description, glyph string }{
		{connection.ProtocolMac, "Mac", "Screen Sharing", "os-mac"},
		{connection.ProtocolRDP, "Windows", "Remote Desktop (RDP)", "os-windows"},
		{connection.ProtocolVNC, "VNC", "Linux or other VNC hosts", "monitor"},
		{connection.ProtocolSSH, "SSH", "Terminal access", "terminal"},
	} {
		badge := protoBadge[item.proto]
		choices.Child(el.Div().Name(item.title).Row().Items(el.Center).Gap(12).Px(16).Py(rowPad).Rounded(18).Bg(colSurface).Border(1, colDivider).CursorPointer().
			Hover(func(style *el.Style) { style.Bg(colField) }).Active(func(style *el.Style) { style.Bg(colDivider) }).
			OnClick(func() {
				a.finishWelcome()
				a.openEditor(a.connectionDefaults(connection.Profile{}, item.proto))
			}).Child(
			el.Div().Size(el.Dp(44)).NoShrink().Rounded(13).Center().Bg(theme.RGB(badge[1])).Child(icon(cx, item.glyph, 23, theme.RGB(badge[0]))),
			el.Div().W(el.Dp(0)).Grow().Gap(4).Child(el.Text(item.title).TextSize(17).Bold(), el.Text(item.description).TextSize(13).TextColor(colMuted)),
			icon(cx, "hide-toolbar-right", 16, colMuted),
		))
	}
	header := el.Div().Center().Gap(16)
	actions := el.Div().Center().Gap(6)
	if compact && columns == 2 {
		header.Row()
		actions.Row().Gap(14)
	}
	header.Child(
		kit.Image(mirage.AppIcon(), "Mirage").Size(logo, logo).Rounded(logo*0.23).Render(cx),
		el.Div().Center().Gap(8).Child(
			el.Text("Welcome to Mirage").TextSize(heading).Bold().TextAlign(el.Center),
			el.Text("Choose how to connect to your computer.").TextSize(16).TextColor(colMuted).TextAlign(el.Center),
		),
	)
	buttonW := min(bodyW, 420)
	if columns == 2 {
		buttonW = 320
	}
	actions.Child(
		primaryButton(el.Div().Name("Find Nearby Computers").Row().Items(el.Center).Center().Gap(9).H(el.Dp(50)).W(el.Dp(buttonW)).Rounded(16)).CursorPointer().OnClick(a.welcomeNearby).Child(icon(cx, "nearby", 20, colWhite), el.Text("Find Nearby Computers").TextSize(16).Medium()),
		el.Div().Name("Skip for Now").H(el.Dp(44)).Px(20).Rounded(14).Center().CursorPointer().Hover(func(style *el.Style) { style.Bg(colField) }).OnClick(a.finishWelcome).Child(el.Text("Skip for Now").TextSize(15).Medium().TextColor(colMuted)),
	)
	content := el.Div().W(el.Dp(bodyW)).Gap(gap).Child(header, choices, actions)
	return el.Div().Grow().Bg(colEditor).TextColor(colInk).Pt(a.safeTop).Pb(a.safeBottom).Pl(a.safeLeft).Pr(a.safeRight).Child(
		el.Div().Name("Welcome page").Grow().H(el.Dp(0)).ScrollY().Child(el.Div().MinH(el.Dp(height)).Py(outerPad).Center().Child(content)))
}
