package ui

import (
	"fmt"
	"image/color"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/motion"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/discovery"
)

const sidebarWidth = 264

// library is the home screen: saved connections as cards, by section.
type library struct {
	a                    *App
	section              string // "all", "recent", or "group:<name>"
	query                string
	menuFor              string // connection whose card menu is open
	homeSidebarCollapsed bool
	sidebarMotion        motion.Value
	// tunnelMenu shows the default WireGuard tunnel's quick switch.
	tunnelMenu bool
	// Selection is navigation state, separate from the active protocol view.
	sessionTarget *connection.Profile
}

func (l *library) Render(cx *el.Context) el.Element {
	w, _ := cx.ViewportSize()
	conns := l.a.store.List()
	root := el.Div().Row().Items(el.Stretch).Grow().TextColor(colInk).Bg(colGround)
	extent := l.homeSidebarExtent(cx, w)
	if extent > 0 {
		if l.a.desktop {
			root.Child(sidebarViewport(extent).Child(l.sidebar(cx, conns).
				Absolute().Left(extent - sidebarWidth).Top(0).Bottom(0)))
		} else {
			root.Child(el.Div().W(el.Dp(sidebarWidth+16)).NoShrink().P(12).Pr(4).Child(l.sidebar(cx, conns).Grow()))
		}
	}
	return root.Child(l.main(cx, conns, w, extent))
}

func (l *library) sidebarVisible(width float32) bool {
	return width >= 700 && !l.sidebarCollapsed()
}

func (l *library) toggleSidebar(cx *el.Context, width float32) el.Element {
	label := "Show sidebar"
	if l.sidebarVisible(width) {
		label = "Hide sidebar"
	}
	return regularGlass(control().ID("toggle-sidebar").Size(el.Dp(44)).NoShrink().Rounded(22)).Center().
		CursorPointer().Name(label).OnClick(func() {
		if l.a.titleNavigation {
			l.toggleSessionSidebar()
			return
		}
		prefs := l.a.store.Preferences()
		prefs.SidebarCollapsed = !prefs.SidebarCollapsed
		if err := l.a.store.SetPreferences(prefs); err != nil {
			l.a.status = "Couldn't save your sidebar preference: " + err.Error()
		}
	}).Child(icon(cx, "sidebar", 20, colInk))
}

func (l *library) search(cx *el.Context) el.Element {
	bg := colField
	radius := float32(10)
	var box *el.DivEl
	if nativeGlassActive() {
		radius = 20
		fill := color.NRGBA{R: 118, G: 118, B: 128, A: 34}
		edge := color.NRGBA{R: 0, G: 0, B: 0, A: 14}
		if activeDarkTheme {
			fill = color.NRGBA{R: 255, G: 255, B: 255, A: 26}
			edge = color.NRGBA{R: 255, G: 255, B: 255, A: 22}
		}
		bg = color.NRGBA{}
		box = el.Div().Row().Items(el.Center).Gap(8).H(el.Dp(40)).Px(14).Rounded(radius).Bg(fill).Border(1, edge)
	} else {
		box = el.Div().Row().Items(el.Center).Gap(8).H(el.Dp(40)).Px(12).Rounded(radius).Bg(bg)
	}
	box.ID("search-box").FocusOnPress("search").Child(
		icon(cx, "search", 16, colMuted),
		el.Input().ID("search").Name("Search connections").Placeholder("Search connections").Bind(&l.query).Border(0, bg).Bg(bg).Grow(),
	)
	if l.query != "" {
		box.Child(control().ID("clear-search").Name("Clear search").Size(el.Dp(24)).NoShrink().Rounded(6).Center().CursorPointer().
			OnClick(func() { l.query = "" }).Child(icon(cx, "close", 14, colMuted)))
	}
	return box
}

func (l *library) sidebar(cx *el.Context, conns []connection.Profile) *el.DivEl {
	floating := !l.a.desktop
	var nav *el.DivEl
	if floating {
		sideTint := color.NRGBA{R: 242, G: 242, B: 247, A: 215}
		if activeDarkTheme {
			sideTint = color.NRGBA{R: 28, G: 28, B: 30, A: 215}
		}
		nav = surfaceGlass(el.Div().W(el.Dp(sidebarWidth)).NoShrink().Rounded(26).Pt(20).Pb(18).Px(14).Gap(20), sideTint)
	} else {
		nav = el.Div().W(el.Dp(sidebarWidth)).NoShrink().Bg(colSidebar).Border(0, colLine).
			Pt(28).Pb(20).Px(16).Gap(22)
	}
	nav.Child(
		el.Div().ID("sidebar-brand").Name("Mirage sidebar header").Row().H(el.Dp(44)).Items(el.Center).Gap(10).Px(8).Child(
			kit.Image(mirage.AppIcon(), "Mirage app icon").Size(30, 30).Fit(kit.ImageContain).Rounded(8).Render(cx),
			el.Text("Mirage").TextSize(20).Bold(),
		),
		l.search(cx),
	)
	item := func(id, label, ic string, count int) el.Element {
		on := l.section == id || l.section == "" && id == "all"
		if floating {
			fg := colInk
			row := control().ID("nav-"+id).Row().Gap(12).H(el.Dp(44)).Px(14).Rounded(22).CursorPointer().
				OnClick(func() { l.section = id }).Name(label).Selected(on)
			if on {
				fg = colAccent
				row.Bg(color.NRGBA{R: 120, G: 120, B: 128, A: 34}).TextColor(fg)
			} else {
				row.TextColor(fg)
			}
			row.Child(icon(cx, ic, 18, fg), el.Text(label).TextSize(15).Medium().Grow())
			if count > 0 {
				row.Child(el.Text(fmt.Sprint(count)).TextSize(13).Mono())
			}
			return row
		}
		bg, fg := colSidebar, colInk
		if on {
			bg, fg = colInk, colGround
		}
		row := control().ID("nav-"+id).Row().Gap(12).H(el.Dp(44)).Px(12).Rounded(10).Bg(bg).TextColor(fg).
			CursorPointer().OnClick(func() { l.section = id }).Name(label).Selected(on).
			Child(icon(cx, ic, 18, fg), el.Text(label).TextSize(15).Grow())
		if count > 0 {
			row.Child(el.Text(fmt.Sprint(count)).TextSize(13).Mono())
		}
		return row
	}
	recentCount, favoriteCount := 0, 0
	groupCounts := make(map[string]int)
	var groups []string
	for _, c := range conns {
		if !c.LastUsed.IsZero() {
			recentCount++
		}
		if c.Favorite {
			favoriteCount++
		}
		if c.Group != "" {
			if groupCounts[c.Group] == 0 {
				groups = append(groups, c.Group)
			}
			groupCounts[c.Group]++
		}
	}
	nav.Child(el.Div().Gap(2).Child(
		el.Text("Connections").TextSize(12).Medium().TextColor(colMuted).Px(12).Pb(6),
		item("all", "All Connections", "grid", len(conns)),
		item("recent", "Recent", "clock", recentCount),
		item("favorites", "Favorites", "star", favoriteCount),
	))
	slices.Sort(groups)
	if len(groups) > 0 {
		g := el.Div().Gap(2).Child(el.Text("Groups").TextSize(12).Medium().TextColor(colMuted).Px(12).Pb(6))
		for _, name := range groups {
			g.Child(item("group:"+name, name, "folder", groupCounts[name]))
		}
		nav.Child(g)
	}
	nav.Child(el.Div().Gap(2).Child(
		el.Text("Discovery").TextSize(12).Medium().TextColor(colMuted).Px(12).Pb(6),
		item("nearby", "Nearby Computers", "nearby", len(l.a.found)),
	), el.Div().Grow(),
		control().Row().Gap(12).H(el.Dp(40)).Px(12).Rounded(10).Hover(func(s *el.Style) { s.Bg(colField) }).CursorPointer().Name("Settings").OnClick(l.a.openSettings).Child(icon(cx, "settings", 18, colMuted), el.Text("Settings").TextSize(15).Medium()),
	)
	return nav
}

// visible filters by section and search.
func (l *library) visible(conns []connection.Profile) []connection.Profile {
	q := strings.ToLower(strings.TrimSpace(l.query))
	var out []connection.Profile
	for _, c := range conns {
		switch {
		case l.section == "recent" && c.LastUsed.IsZero():
			continue
		case l.section == "favorites" && !c.Favorite:
			continue
		case strings.HasPrefix(l.section, "group:") && c.Group != strings.TrimPrefix(l.section, "group:"):
			continue
		case q != "" && !strings.Contains(strings.ToLower(c.Title()+" "+c.Host+" "+c.Group+" "+protoLabel[c.Proto]), q):
			continue
		}
		out = append(out, c)
	}
	return out
}

func (l *library) main(cx *el.Context, conns []connection.Profile, width, sidebarExtent float32) el.Element {
	title := "All Connections"
	switch {
	case l.section == "recent":
		title = "Recent"
	case l.section == "favorites":
		title = "Favorites"
	case l.section == "nearby":
		title = "Nearby Computers"
	case strings.HasPrefix(l.section, "group:"):
		title = strings.TrimPrefix(l.section, "group:")
	}
	page := el.Div().Grow().W(el.Dp(0))
	padding := float32(32)
	if width < 700 {
		padding = 20
	}
	body := el.Div().ID("library-content").Name("Connection list").H(el.Dp(0)).Grow().ScrollY().Px(padding).Pb(24).Gap(22)
	actions := el.Div().Row().Gap(12)
	if sw := l.tunnelSwitch(cx, width < 700); sw != nil {
		actions.Child(sw)
	}
	if width >= 700 {
		actions.Child(l.viewPicker(cx))
	}
	accentInk := theme.RGB(0xFFFFFF)
	newConnection := prominentGlass(control().ID("new").Row().Gap(8).H(el.Dp(44)).Px(18).Rounded(22).TextColor(accentInk), colAccent).
		CursorPointer().Name("New Connection").OnClick(func() { l.a.openEditor(connection.Profile{}) }).
		Child(icon(cx, "plus", 20, accentInk))
	if width >= 700 {
		newConnection.Child(el.Text("New Connection").TextSize(15).Medium())
	} else {
		newConnection.Size(el.Dp(44)).Px(0).Center().NoShrink()
	}
	actions.Child(newConnection)
	header := el.Div().Name("Connection header").NoShrink().Pt(28).Px(padding).Pb(22).Gap(16)
	if !nativeGlassActive() {
		header.Bg(colGround)
	}
	if width >= 700 {
		row := el.Div().Row().Gap(12)
		if !l.a.titleNavigation {
			row.Child(l.toggleSidebar(cx, width))
		}
		header.Child(row.Child(el.Div().Grow(), actions))
	}
	titleSize := float32(28)
	if width < 700 {
		titleSize = 22
		header.Pt(12).Pb(16)
	}
	titleRow := el.Div().Row().Gap(8).MinH(el.Dp(44)).Child(
		el.Text(title).Name("Connection section title").TextSize(titleSize).Bold().Grow().W(el.Dp(0)).MaxLines(1),
	)
	if width < 700 {
		titleRow.Child(actions)
	}
	if !l.sidebarVisible(width) {
		titleRow.Child(regularGlass(control().ID("compact-settings").NoShrink().Size(el.Dp(44)).Rounded(22)).
			Center().CursorPointer().
			Name("Settings").OnClick(l.a.openSettings).Child(icon(cx, "settings", 20, colInk)))
	}
	header.Child(titleRow)
	if !l.a.desktop {
		topPad := float32(138)
		if width < 700 {
			topPad = 76
		}
		body.Pt(topPad)
		header.OnScroll(el.ScrollRange{Min: -1, Max: 1}, el.ScrollRange{Min: -1, Max: 1}, func(el.ScrollEvent) {})
		page.Child(body, header.Absolute().Top(0).Left(0).Right(0))
	} else {
		page.Child(header, body)
	}
	if !l.sidebarVisible(width) {
		body.Child(l.search(cx), l.compactNavigation(conns))
		if width < 700 {
			body.Child(l.viewPicker(cx))
		}
	}
	if s := l.a.status; s != "" {
		body.Child(el.Div().Row().Gap(10).P(12).Rounded(10).Bg(colStatusBg).TextColor(colStatusInk).Child(
			el.Text(s).TextSize(14).Grow(),
			control().ID("dismiss-status").CursorPointer().OnClick(func() { l.a.status = "" }).Name("Dismiss message").Child(icon(cx, "close", 16, colStatusInk)),
		))
	}
	if l.section == "" || l.section == "all" || l.section == "nearby" {
		body.Child(l.discoverySection(cx, conns, width))
		if l.section == "nearby" {
			return page
		}
	}
	shown := l.visible(conns)
	if len(shown) == 0 {
		msg := "Your computers will appear here. Choose New Connection to get started."
		if len(conns) > 0 {
			msg = "No connections found."
		}
		body.Child(el.Div().Py(80).Center().Child(el.Text(msg).TextSize(15).TextColor(colMuted)))
		return page
	}
	activeSessions := l.a.allSessions()
	activeIDs := make(map[string]bool, len(activeSessions))
	for _, s := range activeSessions {
		if s != nil && s.conn.ID != "" {
			activeIDs[s.conn.ID] = true
		}
	}
	if l.a.store.PreferencesSnapshot().View == "list" {
		list := el.Div().Gap(8)
		for _, profile := range shown {
			list.Child(l.listCard(cx, profile, activeIDs[profile.ID]))
		}
		body.Child(list)
		return page
	}
	available := width - 2*padding - sidebarExtent
	cols := max(1, int((available+18)/258))
	grid := el.Div().Grid(cols).Gap(18).MaxW(el.Dp(float32(cols*360 + (cols-1)*18)))
	for _, c := range shown {
		grid.Child(l.card(cx, c, activeIDs[c.ID]))
	}
	body.Child(grid)
	return page
}

func (l *library) card(cx *el.Context, c connection.Profile, active bool) el.Element {
	openCard := func() {
		if active {
			l.a.openOrSelectSession(c)
			return
		}
		l.a.connect(c)
	}
	thumb := control().H(el.Dp(158)).Rounded(12).Bg(theme.RGB(0x3E5C6E)).Border(1, colLine).
		Hover(func(s *el.Style) { s.BorderColor(colMuted) }).
		CursorPointer().Name("Connect to " + c.Title()).OnClick(openCard)
	if c.Proto == connection.ProtocolSSH {
		thumb.Bg(theme.RGB(0x19262B)).Child(el.Div().Grow().Center().Gap(8).Child(icon(cx, "terminal", 28, theme.RGB(0x9BD2BC)), el.Text("Open SSH terminal").TextSize(12).TextColor(theme.RGB(0xD0DCE3))))
	} else if img := l.a.store.ThumbnailAsync(c.ID, func() { core.Update(func() {}) }); img != nil {
		thumb.Child(kit.Image(img, "Preview of "+c.Title()).Size(0, 158).Fit(kit.ImageContain).Rounded(12).Render(cx))
	} else {
		thumb.Child(el.Div().Grow().Center().Gap(8).Child(icon(cx, protoIcon(c.Proto), 28, theme.RGB(0xD0DCE3)), el.Text("Connect to see a preview").TextSize(12).TextColor(theme.RGB(0xD0DCE3))))
	}
	if active {
		thumb.Child(el.Div().Absolute().Left(8).Top(8).Row().Items(el.Center).Gap(5).Px(8).Py(3).Rounded(6).
			Bg(colOnline).TextColor(colSurface).Child(
			el.Div().Size(el.Dp(6)).Rounded(3).Bg(colSurface),
			el.Text("Connected").TextSize(11).Medium(),
		))
	}
	if c.Favorite {
		thumb.Child(el.Div().Absolute().Top(10).Right(10).Size(el.Dp(28)).Rounded(8).Bg(colSurface).Center().Child(icon(cx, "star", 16, colAccent)))
	}
	badge := protoBadge[c.Proto]
	thumb.Child(el.Div().Absolute().Left(8).Bottom(8).Px(8).Py(2).Rounded(6).
		Bg(theme.RGB(badge[1])).TextColor(theme.RGB(badge[0])).Child(el.Text(protoLabel[c.Proto]).TextSize(11).Medium()))
	when := "Not yet connected"
	if !c.LastUsed.IsZero() {
		when = sinceText(c.LastUsed)
	}
	id := "card-" + c.ID
	card := el.Div().ID(id).Gap(10).Name(c.Title()).
		OnContextMenu(func() { l.menuFor = c.ID }).
		Child(thumb, el.Div().Row().Items(el.Start).Gap(8).Child(
			control().Grow().Gap(2).CursorPointer().Name("Connect to "+c.Title()).OnClick(openCard).Child(
				el.Text(c.Title()).TextSize(15).Medium().MaxLines(1),
				el.Text(c.Host).TextSize(12).Mono().TextColor(colMuted).MaxLines(1),
			),
			el.Div().Gap(3).Items(el.End).Child(
				control().ID("card-more-"+c.ID).W(el.Dp(44)).H(el.Dp(32)).Center().CursorPointer().Name("Options for "+c.Title()).
					OnClick(func() { l.menuFor = c.ID }).Child(icon(cx, "more", 18, colMuted)),
				el.Text(when).TextSize(12).TextColor(colMuted),
			),
		))
	if l.menuFor == c.ID {
		cx.Overlay("card-menu", el.Anchored(id, l.cardMenu(c)).OnDismiss(func() { l.menuFor = "" }))
	}
	return card
}

func (l *library) cardMenu(c connection.Profile) el.Element {
	row := func(id, label string, danger bool, fn func()) el.Element {
		fg := colInk
		if danger {
			fg = theme.RGB(0xB3261E)
		}
		return control().ID(id).H(el.Dp(44)).Px(16).Row().TextColor(fg).CursorPointer().Name(label).
			Hover(func(s *el.Style) { s.Bg(colGround) }).
			OnClick(func() { l.menuFor = ""; fn() }).Child(el.Text(label).TextSize(15))
	}
	favorite := "Add to Favorites"
	if c.Favorite {
		favorite = "Remove from Favorites"
	}
	return el.Div().W(el.Dp(220)).Py(6).Rounded(12).Bg(colSurface).Border(1, colLine).Shadow(theme.ElevationMd).Child(
		row("menu-connect", "Connect", false, func() { l.a.connect(c) }),
		row("menu-edit", "Edit", false, func() { l.a.openEditor(c) }),
		row("menu-favorite", favorite, false, func() {
			if profile, ok := l.a.store.Get(c.ID); ok {
				profile.Favorite = !profile.Favorite
				if _, err := l.a.store.Put(profile); err != nil {
					l.a.status = "Couldn't update favorites: " + err.Error()
				}
			}
		}),
		row("menu-delete", "Delete", true, func() { l.a.deleting = &c }),
	)
}

func (l *library) viewPicker(cx *el.Context) el.Element {
	currentView := l.a.store.PreferencesSnapshot().View
	setView := func(id string) {
		prefs := l.a.store.Preferences()
		prefs.View = id
		if err := l.a.store.SetPreferences(prefs); err != nil {
			l.a.status = "Couldn't save your view preference: " + err.Error()
		}
	}
	row := el.Div().Name("View layout").Row().W(el.Dp(96)).H(el.Dp(36)).NoShrink().P(3).Gap(2).Rounded(18).Bg(colViewTrack)
	for _, view := range []struct{ id, label string }{{"grid", "Grid view"}, {"list", "List view"}} {
		on := currentView == view.id || currentView == "" && view.id == "grid"
		button := control().Selected(on).ID("view-" + view.id).W(el.Dp(44)).H(el.Dp(30)).Rounded(15).Center().CursorPointer().Name(view.label).OnClick(func() {
			setView(view.id)
		}).Child(icon(cx, view.id, 17, colInk))
		if on {
			button.Bg(colSurface)
		}
		row.Child(button)
	}
	return row
}

func (l *library) compactNavigation(conns []connection.Profile) el.Element {
	row := el.Div().Row().Gap(10)
	sections := [][2]string{{"all", "All"}, {"recent", "Recent"}, {"favorites", "Favorites"}, {"nearby", "Nearby"}}
	for _, profile := range conns {
		if profile.Group != "" && !slices.Contains(sections, [2]string{"group:" + profile.Group, profile.Group}) {
			sections = append(sections, [2]string{"group:" + profile.Group, profile.Group})
		}
	}
	for _, section := range sections {
		on := l.section == section[0] || l.section == "" && section[0] == "all"
		button := choiceControl(on, false).ID("compact-" + section[0]).NoShrink().H(el.Dp(36)).Px(16).Rounded(18).Center().CursorPointer().Name(section[1]).
			OnClick(func() { l.section = section[0] }).Child(el.Text(section[1]).TextSize(14).Medium())
		row.Child(button)
	}
	return el.Div().ScrollX().Scrollbars(el.ScrollbarHidden).Child(row)
}

func (l *library) listCard(cx *el.Context, c connection.Profile, active bool) el.Element {
	symbol := protoIcon(c.Proto)
	openCard := func() {
		if active {
			l.a.openOrSelectSession(c)
			return
		}
		l.a.connect(c)
	}
	id := "card-" + c.ID
	badge := protoBadge[c.Proto]
	meta := el.Div().Row().Items(el.Center).Gap(8).Child(
		el.Text(c.Host).TextSize(12).Mono().TextColor(colMuted).MaxLines(1),
		el.Div().Px(6).Py(1).Rounded(5).Bg(theme.RGB(badge[1])).TextColor(theme.RGB(badge[0])).Child(el.Text(protoLabel[c.Proto]).TextSize(10).Medium()),
	)
	if !c.LastUsed.IsZero() {
		meta.Child(el.Text("· "+sinceText(c.LastUsed)).TextSize(11).TextColor(colMuted).MaxLines(1))
	}
	card := control().ID(id).Row().Items(el.Center).Gap(14).P(14).Rounded(12).Bg(colSurface).Border(1, colLine).
		Hover(func(s *el.Style) { s.BorderColor(colMuted) }).
		Name(c.Title()).OnContextMenu(func() { l.menuFor = c.ID }).Child(
		control().Grow().Row().Items(el.Center).Gap(14).CursorPointer().Name("Connect to "+c.Title()).OnClick(openCard).Child(
			el.Div().Size(el.Dp(44)).Rounded(10).Bg(colGround).Center().Child(icon(cx, symbol, 22, colMuted)),
			el.Div().Grow().Gap(3).Child(el.Text(c.Title()).TextSize(15).Medium().MaxLines(1), meta),
		),
	)
	if active {
		card.Child(el.Div().Row().Items(el.Center).Gap(5).Px(8).Py(3).Rounded(6).Bg(colOnline).TextColor(colSurface).Child(
			el.Div().Size(el.Dp(6)).Rounded(3).Bg(colSurface),
			el.Text("Connected").TextSize(11).Medium(),
		))
	}
	if c.Favorite {
		card.Child(icon(cx, "star", 18, colAccent))
	}
	card.Child(control().ID("card-more-" + c.ID).Size(el.Dp(44)).Center().CursorPointer().Name("Options for " + c.Title()).OnClick(func() { l.menuFor = c.ID }).Child(icon(cx, "more", 18, colMuted)))
	if l.menuFor == c.ID {
		cx.Overlay("card-menu", el.Anchored(id, l.cardMenu(c)).OnDismiss(func() { l.menuFor = "" }))
	}
	return card
}

func savedEndpoints(conns []connection.Profile) map[string]connection.Profile {
	savedByEndpoint := make(map[string]connection.Profile, len(conns))
	for _, profile := range conns {
		ep := discoveryEndpoint(profile.Host, profile.Proto)
		if _, exists := savedByEndpoint[ep]; !exists {
			savedByEndpoint[ep] = profile
		}
	}
	return savedByEndpoint
}

func (l *library) discovered() []discovery.Service {
	return l.discoveredWith(savedEndpoints(l.a.store.List()))
}

func (l *library) discoveredWith(savedByEndpoint map[string]connection.Profile) []discovery.Service {
	if l.section == "nearby" {
		return l.a.found
	}
	var found []discovery.Service
	for _, candidate := range l.a.found {
		if _, saved := savedByEndpoint[discoveryEndpoint(candidate.Host, candidate.Proto)]; !saved {
			found = append(found, candidate)
		}
	}
	return found
}

func discoveryEndpoint(host, protocol string) string {
	protocolKey, defaultPort := connection.ProtocolVNC, "5900"
	if protocol == connection.ProtocolSSH {
		protocolKey, defaultPort = connection.ProtocolSSH, "22"
	} else if protocol == connection.ProtocolRDP {
		protocolKey, defaultPort = connection.ProtocolRDP, "3389"
	}
	host = strings.TrimSpace(host)
	name, port, err := net.SplitHostPort(host)
	if err != nil {
		name, port = strings.Trim(host, "[]"), defaultPort
	}
	if ip := net.ParseIP(name); ip != nil {
		name = ip.String()
	}
	return protocolKey + "/" + net.JoinHostPort(strings.TrimSuffix(strings.ToLower(name), "."), port)
}

func (l *library) discoverySection(cx *el.Context, conns []connection.Profile, width float32) el.Element {
	label := "Available on your network"
	if l.a.scanning {
		label = "Looking for nearby computers…"
	}
	section := el.Div().Gap(10).Child(el.Div().Row().Child(el.Text(label).TextSize(13).Medium().TextColor(colMuted).Grow(),
		control().ID("scan-again").H(el.Dp(36)).Px(10).Center().CursorPointer().Name("Scan again").Disabled(l.a.scanning).OnClick(l.a.scan).Child(icon(cx, "refresh", 16, colMuted))))
	savedByEndpoint := savedEndpoints(conns)
	discovered := l.discoveredWith(savedByEndpoint)
	grid := el.Div().Grid(2).Gap(12)
	if width < 900 {
		grid.Grid(1)
	}
	for _, candidate := range discovered {
		name, protocol := candidate.Name, protoLabel[candidate.Proto]
		actionLabel, actionName := "Add", "Add "+candidate.Name
		action := func() {
			prefs := l.a.store.Preferences()
			l.a.openEditor(connection.Profile{Name: candidate.Name, Host: candidate.Host, Proto: candidate.Proto, Quality: prefs.Quality, Clip: prefs.Clipboard})
		}
		if profile, saved := savedByEndpoint[discoveryEndpoint(candidate.Host, candidate.Proto)]; saved {
			name, protocol = profile.Title(), protoLabel[profile.Proto]+" · Saved"
			actionLabel, actionName = "Connect", "Connect to "+profile.Title()
			action = func() { l.a.connect(profile) }
		}
		grid.Child(el.Div().Row().Gap(12).P(10).Rounded(12).Bg(colSurface).Border(1, colLine).BorderDashed(true).Child(
			el.Div().Size(el.Dp(36)).Rounded(9).Bg(colGround).Center().Child(icon(cx, "monitor", 18, colMuted)),
			el.Div().Grow().W(el.Dp(0)).Gap(3).Child(el.Text(name).TextSize(15).Medium().MaxLines(1), el.Text(candidate.Host).TextSize(12).Mono().TextColor(colMuted).MaxLines(1), el.Text(protocol).TextSize(11).TextColor(colMuted).MaxLines(1)),
			secondaryButton(control().ID("add-found-"+candidate.Host).H(el.Dp(36)).Px(16).NoShrink().Rounded(18)).
				Center().CursorPointer().Name(actionName).OnClick(action).
				Child(el.Text(actionLabel).TextSize(14).Medium()),
		))
	}
	if len(discovered) == 0 && !l.a.scanning {
		message := "No new computers found. You can still add one with New Connection."
		if l.section == "nearby" {
			message = "No computers found. Enable remote desktop on the other computer, or add it manually."
		}
		section.Child(el.Text(message).TextSize(13).TextColor(colMuted))
	}
	return section.Child(grid)
}

func sinceText(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "Just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}
