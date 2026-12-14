package ui

import (
	"errors"
	"github.com/dyike/mirage/internal/nativefield"
	"strings"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/tunnel"
)

// ErrScanCancelled is what Options.ScanQR reports when the user closes the
// camera without scanning.
var ErrScanCancelled = errors.New("scan cancelled")

// wireguard lists the WireGuard configurations in Settings. Choosing one
// makes it the default; imports and deletions apply at once, like the
// vault entries that hold their keys.
func (settings *settings) wireguard(cx *el.Context) el.Element {
	a := settings.a
	var rows []el.Element
	if a.vault == nil {
		rows = append(rows, el.Div().P(16).Child(el.Text("WireGuard needs secure key storage, which isn't available on this device.").TextSize(14).TextColor(colMuted)))
		return formGroup("WireGuard", rows...)
	}
	tunnels := a.store.Tunnels()
	if len(tunnels) > 0 {
		rows = append(rows, settings.tunnelChoice("none", "None", "Connect directly unless a connection chooses a tunnel", settings.prefs.DefaultTunnel == ""))
	}
	for _, t := range tunnels {
		rows = append(rows, settings.tunnelChoice(t.ID, t.Name, tunnelSummary(t), settings.prefs.DefaultTunnel == t.ID))
	}
	actions := el.Div().Row().Gap(8).P(12)
	if a.scanQR != nil {
		actions.Child(kit.Button("Scan QR Code", settings.scanTunnel).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx))
	}
	actions.Child(kit.Button("Paste Configuration", func() { a.tunnelImport = newTunnelImport(a, "") }).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx))
	rows = append(rows, actions)
	rows = append(rows, el.Div().Px(16).Pb(14).Child(el.Text("The default tunnel carries connections to addresses it routes, except on a network this device is on. Mirage runs the tunnel itself, alongside any VPN app.").TextSize(12).TextColor(colMuted).LineHeight(1.4)))
	return formGroup("WireGuard", rows...)
}

func (settings *settings) tunnelChoice(id, name, detail string, on bool) el.Element {
	a := settings.a
	row := el.Div().ID("wg-" + id).Row().MinH(el.Dp(56)).Px(16).Gap(12).CursorPointer().Name("Default tunnel: " + name).Selected(on).
		FocusStyle(noFocusOutline).OnClick(func() { settings.setDefaultTunnel(id) })
	mark := el.Text("").W(el.Dp(18))
	if on {
		mark = el.Text("✓").W(el.Dp(18)).TextSize(16).Bold().TextColor(colAccent)
	}
	text := el.Div().Grow().Gap(2).Child(el.Text(name).TextSize(16))
	if id == "none" {
		text.Child(el.Text(detail).TextSize(12).TextColor(colMuted))
	} else if detail != "" {
		text.Child(el.Text(detail).TextSize(12).Mono().TextColor(colMuted))
	}
	row.Child(mark, text)
	if id != "none" {
		row.Child(el.Div().ID("wg-delete-" + id).H(el.Dp(36)).Px(10).Rounded(8).Center().CursorPointer().Name("Delete " + name).
			FocusStyle(noFocusOutline).OnClick(func() {
			if err := a.deleteTunnel(id); err != nil {
				settings.err = "Couldn't delete " + name + ": " + err.Error()
				return
			}
			if settings.prefs.DefaultTunnel == id {
				settings.prefs.DefaultTunnel = ""
			}
		}).Child(el.Text("Delete").TextSize(14).TextColor(theme.RGB(0xB3261E))))
	}
	return row
}

// setDefaultTunnel saves the choice at once, keeping the other settings
// in the form until Save.
func (settings *settings) setDefaultTunnel(id string) {
	if id == "none" {
		id = ""
	}
	prefs := settings.a.store.Preferences()
	prefs.DefaultTunnel = id
	if err := settings.a.store.SetPreferences(prefs); err != nil {
		settings.err = "Couldn't save the default tunnel: " + err.Error()
		return
	}
	settings.prefs.DefaultTunnel = id
}

func (settings *settings) scanTunnel() {
	a := settings.a
	a.scanQR(func(text string, err error) {
		core.Update(func() {
			switch {
			case errors.Is(err, ErrScanCancelled):
			case err != nil:
				settings.err = "Couldn't scan: " + err.Error()
			default:
				a.tunnelImport = newTunnelImport(a, text)
			}
		})
	})
}

// tunnelImport reads WireGuard configurations from pasted or scanned text:
// a wg-quick file or a Surge profile's [WireGuard …] sections.
type tunnelImport struct {
	a    *App
	text string
	name string
	err  string
}

func newTunnelImport(a *App, text string) *tunnelImport {
	return &tunnelImport{a: a, text: text}
}

func (ti *tunnelImport) Render(cx *el.Context) el.Element {
	width, height := cx.ViewportSize()
	w, radius, pad := min(520, width-32), float32(16), float32(24)
	if width < 600 {
		w, pad = width-24, 18
	}
	// Wrap each input in an outer bordered container inset by 2dp so mobile
	// native UITextField/UITextView overlays (which paint an opaque colSurface
	// background on focus) never cover the border or shift color.
	wrappedField := func(id string, in *el.InputEl, style nativefield.Style) el.Element {
		clean := in.Px(10).Bg(colSurface).TextColor(colInk).Border(0, colSurface).FocusStyle(noFocusOutline)
		return el.Div().P(2).Rounded(10).Bg(colSurface).Border(1, colLine).
			FocusOnPress(id).Child(ti.a.localField(cx, id, styleValuePtr(ti, id), clean, style, nil))
	}
	form := el.Div().ID("tunnel-import").Name("Import WireGuard").W(el.Dp(w)).MaxH(el.Dp(height-32)).ScrollY().P(pad).Gap(16).
		Rounded(radius).Bg(colGround).TextColor(colInk).Border(1, colLine).Shadow(theme.ElevationLg).Child(
		el.Div().Gap(6).Child(
			el.Text("Import WireGuard").TextSize(20).Bold(),
			el.Text("Paste a configuration exported by WireGuard or your router, or the [WireGuard] sections of a Surge profile. Keys are saved securely on this device.").
				TextSize(13).TextColor(colMuted).LineHeight(1.45),
		),
		el.Div().Gap(6).Child(
			el.Text("Name").TextSize(13).Medium().TextColor(colMuted).Pl(2),
			wrappedField("wg-name", el.Input().H(el.Dp(40)), nativefield.Style{Label: "Name", Hint: "Optional, e.g. Home", Size: 15, Padding: 10}),
		),
		el.Div().Gap(6).Child(
			el.Text("Configuration").TextSize(13).Medium().TextColor(colMuted).Pl(2),
			wrappedField("wg-text", el.TextArea().AutoGrow(6, 14).Py(8).Mono().TextSize(12), nativefield.Style{Label: "Configuration", Hint: "[Interface]\nPrivateKey = …\nAddress = …\n\n[Peer]\nPublicKey = …\nEndpoint = …\nAllowedIPs = …", Multiline: true, Mono: true, Size: 12, Padding: 10}),
		),
	)
	if ti.err != "" {
		form.Child(el.Div().Px(12).Py(10).Rounded(8).Bg(colStatusBg).Child(
			el.Text(ti.err).TextSize(13).TextColor(colStatusInk).LineHeight(1.4),
		))
	}
	return form.Child(el.Div().Row().Gap(10).Justify(el.End).Pt(4).Child(
		kit.Button("Cancel", func() { ti.a.tunnelImport = nil }).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx),
		kit.Button("Import", ti.save).Variant(kit.ButtonPrimary).Appearance(quietButtonAppearance).Render(cx),
	))
}

func styleValuePtr(ti *tunnelImport, id string) *string {
	if id == "wg-name" {
		return &ti.name
	}
	return &ti.text
}

func (ti *tunnelImport) save() {
	configs, err := tunnel.Parse(ti.text)
	if err != nil {
		ti.err = "Couldn't read this configuration: " + err.Error()
		return
	}
	name := strings.TrimSpace(ti.name)
	a := ti.a
	var first string
	for i, cfg := range configs {
		cfg.Name = tunnelName(cfg)
		if name != "" {
			cfg.Name = name
			if len(configs) > 1 {
				cfg.Name = name + " " + cfg.Name
			}
		}
		saved, err := a.saveTunnel(cfg)
		if err != nil {
			ti.err = "Couldn't save " + cfg.Name + ": " + err.Error()
			return
		}
		if i == 0 {
			first = saved.ID
		}
	}
	// The first configuration becomes the default when there is none yet.
	if a.store.Preferences().DefaultTunnel == "" {
		if a.settings != nil {
			a.settings.setDefaultTunnel(first)
		} else {
			prefs := a.store.Preferences()
			prefs.DefaultTunnel = first
			a.store.SetPreferences(prefs)
		}
	}
	a.tunnelImport = nil
}

// tunnelPicker chooses a connection's tunnel in the editor: the default,
// none, or one configuration. Hidden until a configuration exists.
func (e *editor) tunnelPicker() el.Element {
	tunnels := e.a.store.Tunnels()
	if len(tunnels) == 0 && e.c.Tunnel == "" {
		return nil
	}
	defaultName := "None"
	if cfg, ok := e.a.store.Tunnel(e.a.store.Preferences().DefaultTunnel); ok {
		defaultName = cfg.Name
	}
	options := []struct{ id, label string }{{"", "Default (" + defaultName + ")"}, {connection.TunnelDirect, "Direct"}}
	known := e.c.Tunnel == "" || e.c.Tunnel == connection.TunnelDirect
	for _, t := range tunnels {
		options = append(options, struct{ id, label string }{t.ID, t.Name})
		known = known || t.ID == e.c.Tunnel
	}
	if !known {
		options = append(options, struct{ id, label string }{e.c.Tunnel, "Deleted configuration"})
	}
	grid := el.Div().Grid(2).Gap(6)
	for _, option := range options {
		on := e.c.Tunnel == option.id
		button := choiceControl(on, false).ID("ed-tunnel-" + option.id).Name("WireGuard: " + option.label).
			MinH(el.Dp(44)).P(8).Rounded(9).Center().CursorPointer().
			OnClick(func() { e.c.Tunnel = option.id }).Child(el.Text(option.label).TextSize(14))
		grid.Child(button)
	}
	return el.Div().P(16).Gap(8).Child(
		el.Text("WireGuard").TextSize(13).Medium().TextColor(colMuted),
		grid,
		el.Text("Default uses the tunnel chosen in Settings when it routes this host and you're away from its network.").TextSize(12).TextColor(colMuted).LineHeight(1.4),
	)
}

// tunnelSwitch changes the default WireGuard tunnel from the home screen,
// once a configuration exists. Compact layouts show the shield alone.
func (l *library) tunnelSwitch(cx *el.Context, compact bool) el.Element {
	a := l.a
	tunnels := a.store.Tunnels()
	if len(tunnels) == 0 {
		return nil
	}
	current, on := a.store.Tunnel(a.store.Preferences().DefaultTunnel)
	label, fg := "Direct", colInk
	if on {
		label, fg = current.Name, colWhite
	}
	var button *el.DivEl
	if compact {
		button = control().ID("tunnel-switch").Size(el.Dp(38)).Rounded(19).Center().NoShrink().
			CursorPointer().Name("WireGuard: " + label).OnClick(func() { l.tunnelMenu = true }).Child(icon(cx, "shield", 17, fg))
		if on {
			prominentGlass(button, colAccent)
		} else {
			regularGlass(button)
		}
	} else {
		button = control().ID("tunnel-switch").Row().Items(el.Center).Gap(7).H(el.Dp(38)).Px(14).Rounded(19).TextColor(fg).NoShrink().
			CursorPointer().Name("WireGuard: " + label).OnClick(func() { l.tunnelMenu = true }).
			Child(icon(cx, "shield", 16, fg), el.Text(label).TextSize(13).Medium().MaxLines(1).MaxW(el.Dp(140)))
		if on {
			prominentGlass(button, colAccent)
		} else {
			regularGlass(button)
		}
	}
	if l.tunnelMenu {
		cx.Overlay("tunnel-menu", el.Anchored("tunnel-switch", l.tunnelSwitchMenu(tunnels, current.ID)).OnDismiss(func() { l.tunnelMenu = false }))
	}
	return button
}

func (l *library) tunnelSwitchMenu(tunnels []tunnel.Config, current string) el.Element {
	a := l.a
	row := func(id, name, detail string) el.Element {
		on := id == current
		mark := el.Text("").W(el.Dp(18))
		if on {
			mark = el.Text("✓").W(el.Dp(18)).TextSize(15).Bold().TextColor(colAccent)
		}
		text := el.Div().Grow().Gap(1).Child(el.Text(name).TextSize(15))
		if detail != "" {
			text.Child(el.Text(detail).TextSize(11).Mono().TextColor(colMuted))
		}
		key := id
		if key == "" {
			key = "none"
		}
		return control().ID("tunnel-menu-"+key).Row().Gap(10).MinH(el.Dp(48)).Px(14).CursorPointer().Name("Use "+name).Selected(on).
			Hover(func(s *el.Style) { s.Bg(colGround) }).
			OnClick(func() {
				l.tunnelMenu = false
				prefs := a.store.Preferences()
				prefs.DefaultTunnel = id
				if err := a.store.SetPreferences(prefs); err != nil {
					a.status = "Couldn't switch WireGuard: " + err.Error()
				}
			}).Child(mark, text)
	}
	menu := el.Div().W(el.Dp(280)).Py(6).Rounded(12).Bg(colSurface).Border(1, colLine).Shadow(theme.ElevationMd).Child(
		el.Text("Default WireGuard").TextSize(12).Medium().TextColor(colMuted).Px(14).Py(6),
		row("", "Direct", ""),
	)
	for _, t := range tunnels {
		menu.Child(row(t.ID, t.Name, tunnelSummary(t)))
	}
	return menu.Child(
		el.Div().H(el.Dp(1)).Bg(colLine).My(4),
		control().ID("tunnel-menu-manage").Row().MinH(el.Dp(44)).Px(14).CursorPointer().Name("Manage WireGuard").
			Hover(func(s *el.Style) { s.Bg(colGround) }).
			OnClick(func() { l.tunnelMenu = false; a.openSettings() }).
			Child(el.Text("Manage WireGuard…").TextSize(15).TextColor(colAccent)),
	)
}
