package ui

import (
	"fmt"
	"image/color"
	"net"
	"runtime"
	"strings"
	"time"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/motion"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/nativefield"
	"github.com/dyike/mirage/pkg/discovery"
)

const sidebarWidth = 316
const dashboardMaxWidth = 780

// Keep at least 504 dp for the detail pane beside the iPad sidebar.
func (a *App) splitLibrary(width float32) bool {
	return a.desktop || width >= sidebarWidth+504
}

// Wide layouts keep the device list beside the details. Narrow tablets use a
// drawer, while phones open a connection directly from the list.
type library struct {
	a                    *App
	shell                *kit.AppShellView
	section              string
	query                string
	selectedID           string
	displayedID          string
	selectionMotion      motion.Value
	macSidebarFraction   motion.Value
	detailRoot           core.Widget
	sidebarGrab          float32
	menuAnchor           string
	topMenuOpen          bool
	homeSidebarCollapsed bool
	sidebarMotion        motion.Value
	tunnelMenu           bool
	sessionTarget        *connection.Profile
}

// isPhoneLayout reports whether the viewport belongs to a phone-class device
// (iPhone in either portrait or landscape, where min(w, h) < 600dp) so phones
// keep their dedicated phone UI on rotation instead of turning into iPad UI.
func (a *App) isPhoneLayout(width, height float32) bool {
	if a.desktop {
		return width < 700
	}
	// Landscape phones are wide but short; a wide desktop window that has been
	// squeezed short must keep its desktop layout.
	return min(width, height) < 600 && width < 1000
}

func (a *App) isPhoneLandscape(width, height float32) bool {
	return a.isPhoneLayout(width, height) && width > height
}

func (l *library) ensureLibraryShell() *kit.AppShellView {
	if l.shell != nil {
		return l.shell
	}
	l.shell = kit.AppShell("").
		HideSidebarOnCollapse(true).
		SidebarWidth(sidebarWidth).
		SidebarLimits(240, 400).
		SidebarHeader(el.ViewFunc(func(cx *el.Context) el.Element {
			row := el.Div().Row().Items(el.Center).Gap(8).Child(l.libraryAddButton(cx))
			// AppShell hides navigation entirely below its compact breakpoint.
			if w, _ := cx.ViewportSize(); w < 700 {
				row.Child(l.optionsButton(cx, false))
			}
			return row
		})).
		CollapseBelow(700).
		Sidebar(el.ViewFunc(func(cx *el.Context) el.Element {
			if l.macSidebarFraction.Animating() {
				return el.Div()
			}
			return l.libraryShellSidebar(cx, l.a.store.List())
		})).
		Footer(el.ViewFunc(func(cx *el.Context) el.Element {
			if l.macSidebarFraction.Animating() {
				return el.Div()
			}
			return l.libraryFooter(cx)
		})).
		Actions(el.ViewFunc(func(cx *el.Context) el.Element {
			return l.libraryShellActions(cx)
		})).
		Content(el.ViewFunc(func(cx *el.Context) el.Element {
			if l.macSidebarFraction.Animating() {
				return el.Div()
			}
			return l.libraryDetail()
		}))
	l.shell.SetCollapsed(l.a.store.PreferencesSnapshot().SidebarCollapsed)
	return l.shell
}

func (l *library) libraryFooter(cx *el.Context) el.Element {
	return el.Div().Px(12).Pb(8).Gap(6).NoShrink().Child(el.Div().H(el.Dp(1)).Bg(colLine), l.sidebarSettings(cx, "library-settings"))
}

// Hyprbars already owns the window titlebar. Use the same library panes
// without AppShell's extra titlebar and horizontal separator.
func (l *library) framedLibrary(cx *el.Context, width float32) el.Element {
	shell := l.shell
	root := el.Div().Grow().Row().Items(el.Stretch).Bg(colEditor)
	if !shell.Collapsed() {
		paneWidth := min(shell.SidebarSize(), max(260, width-320))
		root.Child(el.Div().W(el.Dp(paneWidth)).NoShrink().Bg(colSidebar).Child(
			el.Div().H(el.Dp(44)).NoShrink(),
			l.libraryShellSidebar(cx, l.a.store.List()), l.libraryFooter(cx)))
		resize := func(w float32) { shell.SidebarWidth(max(260, min(400, width-320, w))) }
		root.Child(el.Div().ID("library-divider").Name("Resize sidebar").Role("separator").Focusable(true).Absolute().Left(paneWidth - 3).Top(0).Bottom(0).W(el.Dp(6)).Items(el.Center).Cursor(pointer.CursorColResize).
			OnDrag(func(e el.DragEvent) {
				switch e.Kind {
				case el.DragStart:
					l.sidebarGrab = e.X
				case el.DragMove:
					resize(paneWidth + e.X - l.sidebarGrab)
				}
			}).OnKey(func(e el.KeyEvent) bool {
			if e.State != el.KeyPress {
				return false
			}
			switch key.Name(e.Name) {
			case key.NameLeftArrow:
				resize(paneWidth - 16)
			case key.NameRightArrow:
				resize(paneWidth + 16)
			case key.NameHome:
				resize(260)
			case key.NameEnd:
				resize(400)
			default:
				return false
			}
			return true
		}).Child(el.Div().W(el.Dp(1)).HFull().Bg(colLine)))
	}
	// Keep the same controls above the scroll viewport in both states.
	root.Child(el.Div().Grow().W(el.Dp(0)).Child(l.libraryDetail()),
		l.libraryButtons(cx).Absolute().Top(10).Left(12))
	return root
}

func libraryToolbarButton(id, name string, click func()) *el.DivEl {
	highlight := func(s *el.Style) { s.Bg(theme.SubtleHover) }
	return control().ID(id).Name(name).Size(el.Dp(32)).NoShrink().Rounded(6).Center().CursorPointer().
		Hover(highlight).FocusStyle(highlight).OnClick(click)
}

// Match AppShell's sidebar outline and transient highlight in custom title bars.
func sidebarToolbarButton(label string, click func()) el.Element {
	pane := el.Div().Absolute().Left(5).Top(1).Bottom(1).W(el.Dp(1)).Bg(theme.Text)
	outline := el.Div().W(el.Dp(18)).H(el.Dp(14)).Rounded(3).Border(1, theme.Text).Child(pane)
	return libraryToolbarButton("toggle-sidebar", label, click).Focusable(true).
		OnDoubleClick(func() {}).Child(outline)
}

func (l *library) libraryAddButton(cx *el.Context) el.Element {
	return libraryToolbarButton("library-add", "Add connection", func() {
		l.a.openEditor(connection.Profile{})
	}).Child(icon(cx, "plus", 18, colInk))
}

func (l *library) libraryButtons(cx *el.Context) *el.DivEl {
	label := "Hide sidebar"
	if l.shell.Collapsed() {
		label = "Show sidebar"
	}
	toggle := sidebarToolbarButton(label, func() {
		l.topMenuOpen = false
		l.shell.SetCollapsed(!l.shell.Collapsed())
	})
	return el.Div().Row().Items(el.Center).Gap(8).NoShrink().Child(toggle, l.libraryAddButton(cx))
}

func (l *library) libraryShellActions(cx *el.Context) el.Element {
	row := el.Div().Row().Items(el.Center).Gap(8)
	if sw := l.tunnelSwitch(cx, false); sw != nil {
		row.Child(sw)
	}
	return row
}

func (l *library) libraryShellSidebar(cx *el.Context, conns []connection.Profile) el.Element {
	filter := l.a.navigationColors().toolButton(cx, "library-filter", "Filter connections", "sliders", l.section != "" || l.topMenuOpen, func() {
		l.topMenuOpen = !l.topMenuOpen
	})
	if l.topMenuOpen {
		cx.Overlay("library-top-menu", el.Anchored("library-filter", l.topMenuPopover(cx, true)).Placement(el.Bottom, el.End).
			OnDismiss(func() { l.topMenuOpen = false }))
	}
	deck := el.Div().Grow().ScrollY().Px(14).Pt(4).Pb(20).Gap(10)
	l.populateDevices(cx, deck, conns, l.visible(conns), l.activeSessionIDs(), true)
	header := el.Div().Row().Items(el.Center).Gap(4).Px(12).Pt(10).Pb(8).NoShrink()
	header.Child(el.Div().W(el.Dp(0)).Grow().Child(l.search(cx, false)), filter)
	return el.Div().Grow().TextColor(colInk).Child(header, deck)
}

func (l *library) libraryDetail() el.Element {
	if l.detailRoot == nil {
		l.detailRoot = el.Root(el.ViewFunc(l.libraryShellContent))
	}
	return el.Widget(l.detailRoot).Grow()
}

func (l *library) libraryShellContent(cx *el.Context) el.Element {
	width, _ := cx.ViewportSize()
	conns := l.a.store.List()
	activeIDs := l.activeSessionIDs()
	shown := l.visible(conns)

	body := el.Div().ID("library-content").Name("Connection list").H(el.Dp(0)).Grow().ScrollY().Px(32).Pt(24).Pb(40).Gap(18)
	if runtime.GOOS == "darwin" {
		// The dashboard heading adds 6dp, aligning it with the search field's 10dp inset.
		body.Pt(4)
	}
	if l.a.externalTitlebar {
		// Keep the scrollable content below the fixed window controls.
		body.Pt(54).Pb(24)
		if width < 520 {
			body.Px(12)
		}
	}
	if s := l.a.status; s != "" {
		body.Child(el.Div().Center().Child(el.Div().W(el.Dp(min(520, max(240, width-64)))).Child(l.statusBanner(cx, s))))
	}
	if sel := l.resolveSelected(shown); sel != nil {
		body.Child(l.machineDashboard(cx, *sel, activeIDs[sel.ID]))
	} else {
		body.Child(l.emptyDashboard(cx, conns))
	}
	page := el.Div().Grow().Bg(colEditor).TextColor(colInk)
	if l.a.externalTitlebar {
		actions := el.Div().Absolute().Top(10).Right(10).Row().Gap(6).Items(el.Center)
		if sw := l.tunnelSwitch(cx, true); sw != nil {
			actions.Child(sw)
		}
		page.Child(body, actions.Child(l.a.windowCloseButton(cx)))
	} else {
		page.Child(body)
	}
	if pill := l.floatingActiveSessionPill(cx, len(shown) > 0); pill != nil {
		page.Child(pill)
	}
	return page
}

func (l *library) Render(cx *el.Context) el.Element {
	if l.a.useLibraryShell() {
		shell := l.ensureLibraryShell()
		w, _ := cx.ViewportSize()
		if w >= 700 || l.a.externalTitlebar {
			collapsed := shell.Collapsed()
			if prefs := l.a.store.PreferencesSnapshot(); prefs.SidebarCollapsed != collapsed {
				prefs.SidebarCollapsed = collapsed
				_ = l.a.store.SetPreferences(prefs)
			}
		}
		if l.a.externalTitlebar {
			return l.framedLibrary(cx, w)
		}
		if runtime.GOOS == "darwin" {
			return l.macLibraryShell(cx)
		}
		return shell.Render(cx)
	}
	w, h := cx.ViewportSize()
	conns := l.a.store.List()
	extent := l.homeSidebarExtent(cx, w, h)
	compact := l.a.isPhoneLayout(w, h) || w < 700

	// Wide iPad and desktop: split view (side-by-side sidebar +
	// unobstructed detail canvas, no overlay scrim).
	if l.a.splitLibrary(w) && !compact {
		row := el.Div().Grow().Row().Items(el.Stretch).TextColor(colInk).Bg(colEditor)
		if extent > 0 {
			drawer := sidebarViewport(extent).H(el.Dp(h)).Child(
				l.sidebar(cx, conns, w).Absolute().Left(extent - sidebarWidth).Top(0).Bottom(0),
			)
			row.Child(drawer)
		}
		row.Child(l.main(cx, conns, w, h, extent))
		if l.a.status != "" {
			top := 14 + l.a.safeTop
			if extent == 0 {
				top = 60 + l.a.safeTop
			}
			left := extent + 24
			maxW := max(220, min(520, w-left-24))
			row.Child(el.Div().Absolute().Top(top).Left(left).Right(24).Center().Child(
				el.Div().W(el.Dp(maxW)).Child(l.statusBanner(cx, l.a.status)),
			))
		}
		return row
	}

	root := el.Div().Grow().TextColor(colInk).Bg(colEditor).Child(
		l.main(cx, conns, w, h, extent),
	)
	if extent > 0 {
		scrim := control().Name("Dismiss sidebar").Absolute().Top(0).Bottom(0).Left(extent).Right(0).
			Bg(color.NRGBA{R: 0, G: 0, B: 0, A: uint8(72 * extent / sidebarWidth)}).
			OnClick(l.collapseSidebar)
		drawer := sidebarViewport(extent).Absolute().Top(0).Bottom(0).Left(0).Child(
			l.sidebar(cx, conns, w).Absolute().Left(extent - sidebarWidth).Top(0).Bottom(0),
		)
		root.Child(scrim, drawer)
	}
	if !compact && l.a.status != "" {
		top := 14 + l.a.safeTop
		if extent == 0 {
			top = 64 + l.a.safeTop
		}
		left := max(24+l.a.safeLeft, extent+24)
		right := 24 + l.a.safeRight
		maxW := max(220, min(520, w-left-right))
		root.Child(el.Div().Absolute().Top(top).Left(left).Right(right).Center().Child(
			el.Div().W(el.Dp(maxW)).Child(l.statusBanner(cx, l.a.status)),
		))
	}
	return root
}

func (l *library) sidebarVisible(width, height float32) bool {
	return !l.a.isPhoneLayout(width, height) && width >= 700 && !l.sidebarCollapsed()
}

func (l *library) setSidebarCollapsed(collapsed bool) {
	if l.a.titleNavigation {
		l.homeSidebarCollapsed = collapsed
		return
	}
	prefs := l.a.store.Preferences()
	if prefs.SidebarCollapsed == collapsed {
		return
	}
	prefs.SidebarCollapsed = collapsed
	if err := l.a.store.SetPreferences(prefs); err != nil {
		l.a.status = "Couldn't save your sidebar preference: " + err.Error()
	}
}

func (l *library) collapseSidebar() {
	l.topMenuOpen = false
	l.setSidebarCollapsed(true)
}

func (l *library) toggleSidebarAction() {
	if l.a.titleNavigation {
		l.toggleSessionSidebar()
		return
	}
	l.setSidebarCollapsed(!l.sidebarCollapsed())
}

// AppShell shares one separator color between its header and resize handle.
// Keep the native drag and resize regions, drawing only the vertical rule.
func (l *library) macLibraryShell(cx *el.Context) el.Element {
	p := theme.Current()
	p.Bg, p.Border = colEditor, color.NRGBA{}
	defer theme.Scope(p)()
	// Animate the fraction so dragging the divider still tracks the pointer directly.
	w, _ := cx.ViewportSize()
	target := float32(1)
	if l.shell.Collapsed() || w < 700 {
		target = 0
	}
	fraction := sidebarExtent(cx, &l.macSidebarFraction, target, w >= 700)
	root := el.Div().Grow().Child(l.shell.Render(cx))
	width := l.shell.SidebarSize()
	extent := width * fraction
	if l.macSidebarFraction.Animating() {
		// AppShell keeps the native header. Move the full-width sidebar and
		// the same scrollable detail root together until the split settles.
		pane := el.Div().Absolute().Top(0).Bottom(0).Left(extent-width).W(el.Dp(width)).Child(
			l.libraryShellSidebar(cx, l.a.store.List()), l.libraryFooter(cx))
		root.Child(el.Div().Row().Items(el.Stretch).Absolute().Left(0).Right(0).Top(macTitleBarHeight).Bottom(0).Bg(colEditor).Child(
			sidebarViewport(extent).Child(pane), el.Div().Grow().W(el.Dp(0)).Child(l.libraryDetail())))
	}
	if fraction > 0 {
		root.Child(el.Div().Absolute().Left(extent - 1).Top(0).Bottom(0).W(el.Dp(1)).Bg(colDivider))
	}
	return root
}

func (l *library) circleChromeButton(cx *el.Context, id, name, glyph string, onDark bool, fn func()) el.Element {
	ink := colInk
	btn := control().ID(id).Name(name).Size(el.Dp(38)).NoShrink().Rounded(19).Center().CursorPointer().OnClick(fn)
	if onDark {
		ink = colWhite
		applyGlass(btn, el.GlassRegular, color.NRGBA{R: 255, G: 255, B: 255, A: 28})
	} else {
		regularGlass(btn)
	}
	return btn.Child(icon(cx, glyph, 18, ink))
}

func (l *library) addButton(cx *el.Context) el.Element {
	return l.circleChromeButton(cx, "library-add", "Add connection", "plus", activeDarkTheme, func() { l.a.openEditor(connection.Profile{}) })
}

func (l *library) sidebarOptions(width, height float32) bool {
	return l.a.desktop || (runtime.GOOS != "android" && width >= 700 && !l.a.isPhoneLayout(width, height))
}

func (l *library) optionsButton(cx *el.Context, inSidebar bool) el.Element {
	btn := l.circleChromeButton(cx, "library-more", "Library options", "more", inSidebar && activeDarkTheme, func() { l.topMenuOpen = !l.topMenuOpen })
	if l.topMenuOpen {
		menu := el.Anchored("library-more", l.topMenuPopover(cx, false)).OnDismiss(func() { l.topMenuOpen = false })
		if inSidebar && l.sidebarOptions(cx.ViewportSize()) {
			menu.Placement(el.Bottom, el.End)
		}
		cx.Overlay("library-top-menu", menu)
	}
	return btn
}

func (l *library) topMenuPopover(cx *el.Context, filtersOnly bool) el.Element {
	menuRow := func(id, name, label, glyph string, checked bool, fn func()) el.Element {
		checkSlot := el.Div().Size(el.Dp(16)).Center().NoShrink()
		if checked {
			checkSlot.Child(iconBold(cx, "check", 16, colAccent))
		}
		return control().ID(id).Name(name).Selected(checked).H(el.Dp(42)).Px(14).Row().Items(el.Center).Gap(10).CursorPointer().
			Hover(func(s *el.Style) { s.Bg(color.NRGBA{R: 128, G: 128, B: 128, A: 28}) }).
			OnClick(func() { l.topMenuOpen = false; fn() }).Child(
			checkSlot,
			icon(cx, glyph, 16, colInk),
			el.Text(label).TextSize(15).Medium().TextColor(colInk).Grow(),
		)
	}
	sep := func() el.Element {
		return el.Div().H(el.Dp(0.5)).Mx(14).My(4).Bg(colDivider)
	}
	filterRow := func(id, label, glyph string) el.Element {
		return menuRow("filter-"+label, "Filter: "+label, label, glyph, l.section == id, func() {
			l.section = id
			if id == "nearby" && (filtersOnly || len(l.a.found) == 0) {
				l.a.scan()
			}
		})
	}
	menu := el.Div().Name("Library menu").W(el.Dp(224)).Py(8).Rounded(24).TextColor(colInk).Shadow(theme.ElevationLg)
	if filtersOnly {
		menu.Name("Connection filters").W(el.Dp(170)).Rounded(12)
	} else {
		menu.Child(menuRow("scan-again", "Scan Nearby", "Scan Nearby", "refresh", false, l.a.scan), sep())
	}
	menu.Child(
		filterRow("", "All", "sessions"),
		filterRow("desktop", "Desktop", "monitor"),
		filterRow("ssh", "SSH", "terminal"),
		filterRow("nearby", "Nearby", "nearby"),
	)
	if !filtersOnly {
		menu.Child(sep(),
			menuRow("menu-settings", "Settings", "Settings", "settings", false, l.a.openSettings))
	}
	if nativeGlassActive() {
		tint := color.NRGBA{R: 255, G: 255, B: 255, A: 175}
		if activeDarkTheme {
			tint = color.NRGBA{R: 40, G: 43, B: 50, A: 175}
		}
		surfaceGlass(menu, tint)
	} else {
		menu.Bg(colSurface).Border(1, colLine)
	}
	return menu
}

func (l *library) search(cx *el.Context, onDark bool) el.Element {
	var box *el.DivEl
	transparent := color.NRGBA{}
	iconInk := colMuted
	textInk := colInk
	if onDark {
		iconInk = color.NRGBA{R: 225, G: 235, B: 242, A: 215}
		textInk = colWhite
	}
	height := float32(38)
	px := float32(14)
	gap := float32(8)
	iconSize := float32(15)
	textSize := float32(14)
	clearSize := float32(22)
	if !l.a.desktop {
		height = 48
		px = 16
		gap = 10
		iconSize = 18
		textSize = 16
		clearSize = 26
	}
	radius := height / 2
	if onDark || activeDarkTheme {
		fill := color.NRGBA{R: 44, G: 47, B: 56, A: 205}
		border := color.NRGBA{R: 255, G: 255, B: 255, A: 38}
		box = el.Div().ID("search-box").FocusOnPress("search").Row().Items(el.Center).Gap(gap).
			H(el.Dp(height)).Px(px).Rounded(radius).Bg(fill).Border(1, border).TextColor(textInk)
		if nativeGlassActive() {
			surfaceGlass(box, color.NRGBA{R: 44, G: 47, B: 56, A: 165})
		}
	} else {
		fill := color.NRGBA{R: 255, G: 255, B: 255, A: 220}
		border := color.NRGBA{R: 0, G: 0, B: 0, A: 22}
		box = el.Div().ID("search-box").FocusOnPress("search").Row().Items(el.Center).Gap(gap).
			H(el.Dp(height)).Px(px).Rounded(radius).Bg(fill).Border(1, border).TextColor(textInk)
		if nativeGlassActive() {
			surfaceGlass(box, color.NRGBA{R: 255, G: 255, B: 255, A: 175})
		}
	}
	searchIn := el.Input().H(el.Dp(height)).TextSize(textSize).Border(0, transparent).Bg(transparent).TextColor(textInk).FocusStyle(noFocusOutline).Grow()
	box.Child(
		icon(cx, "search", iconSize, iconInk),
		l.a.localField(cx, "search", &l.query, searchIn, nativefield.Style{
			Label:       "Search connections",
			Hint:        "Search or add host",
			Dark:        onDark || activeDarkTheme,
			Transparent: true,
			Size:        int(textSize),
			Padding:     0,
		}, nil),
	)
	if l.query != "" {
		box.Child(control().ID("clear-search").Name("Clear search").Size(el.Dp(clearSize)).NoShrink().Rounded(clearSize / 2).Center().CursorPointer().
			OnClick(func() { l.query = "" }).Child(icon(cx, "close", iconSize-3, iconInk)))
	}
	return box
}

func (l *library) dismissSearch(cx *el.Context) {
	cx.Focus("")
	nativefield.Dismiss()
	if l.a.softwareKeyboard != nil {
		l.a.softwareKeyboard(false)
	}
}

func (l *library) activeSessionIDs() map[string]bool {
	activeSessions := l.a.allSessions()
	activeIDs := make(map[string]bool, len(activeSessions))
	for _, s := range activeSessions {
		if s != nil && s.conn.ID != "" {
			activeIDs[s.conn.ID] = true
		}
	}
	return activeIDs
}

// Keep the protocol visible even when a connection is active.
func deviceSummary(cx *el.Context, proto, title, endpoint string, status el.Element) el.Element {
	badge := protoBadge[proto]
	ink, tint := theme.RGB(badge[0]), theme.RGB(badge[1])
	glyph := protoIcon(proto)
	if proto == connection.ProtocolVNC {
		glyph = "monitor"
	}
	return el.Div().Row().Items(el.Center).Gap(12).Child(
		el.Div().Size(el.Dp(42)).NoShrink().Rounded(13).Center().Bg(tint).Child(icon(cx, glyph, 22, ink)),
		el.Div().Grow().W(el.Dp(0)).Gap(4).Child(
			el.Div().Row().Items(el.Center).Gap(6).Child(
				el.Text(title).TextSize(17).Bold().TextColor(colInk).MaxLines(1).Grow(),
				el.Div().NoShrink().Px(7).Py(3).Rounded(7).Bg(tint).Child(el.Text(shortProtoLabel(proto)).TextSize(11).Medium().TextColor(ink)),
			),
			connectionValue(endpoint).TextSize(13).TextColor(colMuted).MaxLines(1),
			status,
		),
	)
}

func (l *library) deviceCard(cx *el.Context, c connection.Profile, active, selected, inDrawer bool) el.Element {
	endpoint := c.Host
	if c.User != "" {
		endpoint = c.User + "@" + c.Host
	}
	status := el.Div().Row().Items(el.Center).Gap(6)
	if active {
		status.Child(el.Div().Size(el.Dp(7)).Rounded(4).Bg(colOnline), el.Text("Active").TextSize(12).Medium().TextColor(colInk))
	} else if !c.LastUsed.IsZero() {
		status.Child(el.Text(sinceText(c.LastUsed)).TextSize(12).TextColor(colMuted))
	} else {
		status.Child(el.Text("Never connected").TextSize(12).TextColor(colMuted))
	}
	if c.Favorite {
		status.Child(el.Text("·  Favorite").TextSize(12).Medium().TextColor(colMuted))
	}
	onTap := func() {
		if inDrawer {
			if active && selected {
				l.a.openOrSelectSession(c)
				return
			}
			l.selectedID = c.ID
			if w, _ := cx.ViewportSize(); !l.a.splitLibrary(w) {
				l.collapseSidebar()
			}
			return
		}
		if active {
			l.a.openOrSelectSession(c)
			return
		}
		l.a.connect(c)
	}

	id := "card-" + c.ID
	if inDrawer {
		id = "sidebar-card-" + c.ID
	}
	name := "Connect to " + c.Title()
	if inDrawer {
		name = "Select " + c.Title()
	}

	card := control().ID(id).Name(name).Selected(selected).NoShrink().Px(14).Py(13).Rounded(16).
		Bg(colSurface).Border(1, colDivider).CursorPointer().Hover(func(s *el.Style) { s.Bg(colField) }).
		OnClick(onTap).OnContextMenu(func() { l.menuAnchor = id })
	if selected {
		fill, border, _, _ := nativeSelectionColors(true, false)
		progress := l.selectionProgress(cx)
		card.Bg(motion.MixColor(colSurface, fill, progress)).Border(1+0.5*progress, motion.MixColor(colDivider, border, progress))
	}
	card.Child(deviceSummary(cx, c.Proto, c.Title(), endpoint, status))
	if l.menuAnchor == id {
		cx.Overlay("card-menu", el.Anchored(id, l.cardMenu(c)).OnDismiss(func() { l.menuAnchor = "" }))
	}
	return card
}

func (l *library) nearbyCard(cx *el.Context, cand discovery.Service, savedByEndpoint map[string]connection.Profile) el.Element {
	name, rightLabel, actionName := cand.Name, "Add", "Add "+cand.Name
	action := func() {
		prefs := l.a.store.Preferences()
		l.a.openEditor(connection.Profile{Name: cand.Name, Host: cand.Host, Proto: cand.Proto, Quality: prefs.Quality, Clip: prefs.Clipboard})
	}
	if profile, saved := savedByEndpoint[discoveryEndpoint(cand.Host, cand.Proto)]; saved {
		name, rightLabel, actionName = profile.Title(), "Open", "Connect to "+profile.Title()
		action = func() { l.a.connect(profile) }
	}
	status := el.Div().Row().Items(el.Center).Gap(6).Child(
		icon(cx, "nearby", 13, colMuted), el.Text("Nearby").Grow().TextSize(12).TextColor(colMuted),
		el.Text(rightLabel).TextSize(13).Medium().TextColor(colAccent))
	return control().Name(actionName).NoShrink().Px(14).Py(13).Rounded(16).Bg(colSurface).Border(1, colDivider).
		CursorPointer().Hover(func(s *el.Style) { s.Bg(colField) }).OnClick(action).Child(deviceSummary(cx, cand.Proto, name, cand.Host, status))
}

// The same search results are shown in the sidebar and on compact screens.
func (l *library) populateDevices(cx *el.Context, list *el.DivEl, conns, shown []connection.Profile, active map[string]bool, sidebar bool) {
	q := strings.ToLower(strings.TrimSpace(l.query))
	count := 0
	if l.section == "nearby" {
		saved := savedEndpoints(conns)
		for _, cand := range l.discoveredWith(saved) {
			if q != "" && !strings.Contains(strings.ToLower(cand.Name+" "+cand.Host+" "+shortProtoLabel(cand.Proto)), q) {
				continue
			}
			list.Child(l.nearbyCard(cx, cand, saved))
			count++
		}
	} else {
		if sidebar {
			l.resolveSelected(shown)
		}
		for _, c := range shown {
			list.Child(l.deviceCard(cx, c, active[c.ID], sidebar && c.ID == l.selectedID, sidebar))
		}
		count = len(shown)
	}
	if qa := l.quickAddRow(cx); qa != nil {
		list.Child(qa)
	}
	if count > 0 {
		return
	}
	if l.section == "nearby" && q == "" {
		list.Child(l.emptyNearby(cx))
	} else if sidebar {
		hint := "No matching computers"
		if len(conns) == 0 && q == "" {
			hint = "Search or add a computer"
		}
		list.Child(el.Div().Py(28).Center().Child(el.Text(hint).TextSize(13).TextColor(colMuted)))
	} else {
		list.Child(l.emptyDashboard(cx, conns))
	}
}

func (l *library) quickAddRow(cx *el.Context) el.Element {
	q := strings.TrimSpace(l.query)
	if q == "" {
		return nil
	}
	return control().Name("Quick add "+q).NoShrink().Row().Items(el.Center).Gap(10).Px(14).Py(11).Rounded(14).
		Bg(colSurface).Border(1, colLine).CursorPointer().OnClick(func() {
		host := q
		l.query = ""
		l.a.openEditor(connection.Profile{Host: host})
	}).Child(
		icon(cx, "plus", 15, colAccent),
		el.Text("Add “"+q+"”").TextSize(13).Medium().TextColor(colAccent).MaxLines(1).Grow(),
	)
}

func (l *library) sidebar(cx *el.Context, conns []connection.Profile, width float32) *el.DivEl {
	onDark := activeDarkTheme
	nav := el.Div().W(el.Dp(sidebarWidth)).NoShrink().Bg(colSidebar).TextColor(colInk)
	moreBtn := l.optionsButton(cx, true)

	deck := el.Div().Grow().ScrollY().Px(14).Pb(20 + l.a.safeBottom).Gap(10)
	l.populateDevices(cx, deck, conns, l.visible(conns), l.activeSessionIDs(), true)

	if l.a.desktop {
		headerRow := el.Div().ID("sidebar-brand").Name("Mirage sidebar header").Row().Items(el.Center).Gap(8).Px(14).Pt(12).Pb(8).NoShrink().Child(
			el.Div().Grow().W(el.Dp(0)).Child(l.search(cx, false)),
		)
		if sw := l.tunnelSwitch(cx, false); sw != nil {
			headerRow.Child(sw)
		}
		headerRow.Child(l.addButton(cx), moreBtn)
		if !l.a.titleNavigation {
			headerRow.Child(l.circleChromeButton(cx, "toggle-sidebar", "Hide sidebar", "sidebar", false, l.toggleSidebarAction))
		}
		nav.Child(headerRow, deck.Pt(4))
		return nav
	}

	topBar := el.Div().ID("sidebar-brand").Name("Mirage sidebar header").Row().H(el.Dp(42)).Items(el.Center).Justify(el.End).Gap(10)
	if sw := l.tunnelSwitch(cx, true); sw != nil {
		topBar.Child(sw)
	}
	topBar.Child(
		l.addButton(cx), moreBtn,
		l.circleChromeButton(cx, "toggle-sidebar", "Hide sidebar", "sidebar", onDark, l.toggleSidebarAction),
	)
	floatingHeader := frostedBar(
		el.Div().Absolute().Top(0).Left(0).Right(0).Pt(10+l.a.safeTop).Px(14).Pb(12).Gap(10).Child(
			topBar,
			l.search(cx, onDark),
		), onDark,
	)
	nav.Child(deck.Pt(132+l.a.safeTop), floatingHeader)
	return nav
}

func shortProtoLabel(proto string) string {
	switch proto {
	case connection.ProtocolMac:
		return "Mac"
	case connection.ProtocolRDP:
		return "RDP"
	case connection.ProtocolSSH:
		return "SSH"
	default:
		return "VNC"
	}
}

func (l *library) resolveSelected(shown []connection.Profile) *connection.Profile {
	if len(shown) == 0 {
		return nil
	}
	for i := range shown {
		if shown[i].ID == l.selectedID {
			return &shown[i]
		}
	}
	l.selectedID = shown[0].ID
	return &shown[0]
}

// visible filters by section and search.
func (l *library) visible(conns []connection.Profile) []connection.Profile {
	q := strings.ToLower(strings.TrimSpace(l.query))
	var out []connection.Profile
	for _, c := range conns {
		switch {
		case l.section == "nearby":
			continue
		case l.section == "desktop" && c.Proto == connection.ProtocolSSH:
			continue
		case l.section == "ssh" && c.Proto != connection.ProtocolSSH:
			continue
		case l.section == "recent" && c.LastUsed.IsZero():
			continue
		case l.section == "favorites" && !c.Favorite:
			continue
		case strings.HasPrefix(l.section, "group:") && c.Group != strings.TrimPrefix(l.section, "group:"):
			continue
		case q != "" && !strings.Contains(strings.ToLower(c.Title()+" "+c.User+"@"+c.Host+" "+c.Group+" "+protoLabel[c.Proto]+" "+shortProtoLabel(c.Proto)), q):
			continue
		}
		out = append(out, c)
	}
	return out
}

func (l *library) main(cx *el.Context, conns []connection.Profile, width, height, sidebarExtent float32) el.Element {
	compact := l.a.isPhoneLayout(width, height) || width < 700
	page := el.Div().Grow()
	activeIDs := l.activeSessionIDs()
	shown := l.visible(conns)

	// Desktop split view & iPad wide detail view.
	if !compact {
		topPad := 64 + l.a.safeTop
		if l.a.splitLibrary(width) {
			topPad -= 36 * sidebarExtent / sidebarWidth
		}
		body := el.Div().ID("library-content").Name("Connection list").H(el.Dp(0)).Grow().ScrollY().Px(32).Pt(topPad).Pb(40 + l.a.safeBottom).Gap(18)
		if sel := l.resolveSelected(shown); sel != nil {
			body.Child(l.machineDashboard(cx, *sel, activeIDs[sel.ID]))
		} else {
			body.Child(l.emptyDashboard(cx, conns))
		}
		page.Child(body)
		if l.a.safeTop > 0 {
			page.Child(el.Div().Absolute().Top(0).Left(0).Right(0).H(el.Dp(l.a.safeTop + 24)).ScrollEdge(false))
		}

		// When the overlay drawer is closed, show quiet floating glass buttons at top-left and top-right.
		if sidebarExtent < sidebarWidth {
			if !l.a.titleNavigation {
				topLeft := el.Div().Absolute().Top(12 + l.a.safeTop).Left(16).Row().Items(el.Center).Gap(10).Child(
					l.circleChromeButton(cx, "toggle-sidebar", "Show sidebar", "sidebar", false, l.toggleSidebarAction),
				)
				page.Child(topLeft.Opacity(1 - sidebarExtent/sidebarWidth))
			}
			topRight := el.Div().Absolute().Top(12 + l.a.safeTop).Right(16).Row().Items(el.Center).Gap(10)
			if sw := l.tunnelSwitch(cx, false); sw != nil {
				topRight.Child(sw)
			}
			topRight.Child(l.addButton(cx))
			if !l.sidebarOptions(width, height) {
				topRight.Child(l.optionsButton(cx, false))
			}
			page.Child(topRight.Opacity(1 - sidebarExtent/sidebarWidth))
		}
		if sidebarExtent == 0 || l.a.splitLibrary(width) {
			if pill := l.floatingActiveSessionPill(cx, len(shown) > 0); pill != nil {
				page.Child(pill)
			}
		}
		return page
	}

	// Compact list with direct access to the editor.
	moreBtn := l.optionsButton(cx, false)
	rightActions := el.Div().Row().Items(el.Center).Gap(8)
	if sw := l.tunnelSwitch(cx, true); sw != nil {
		rightActions.Child(sw)
	}
	rightActions.Child(l.addButton(cx), moreBtn)

	titleBlock := el.Div().Grow().W(el.Dp(0)).Gap(2).Child(
		el.Text("Mirage").Name("Connection section title").TextSize(28).Bold().MaxLines(1),
	)
	if len(conns) > 0 || l.section != "" {
		var sub string
		switch l.section {
		case "nearby":
			sub = "Nearby"
		case "desktop":
			sub = fmt.Sprintf("%d Desktop", len(shown))
		case "ssh":
			sub = fmt.Sprintf("%d SSH", len(shown))
		default:
			sub = fmt.Sprintf("%d Computers", len(conns))
			if len(conns) == 1 {
				sub = "1 Computer"
			}
		}
		if strings.TrimSpace(l.query) != "" && l.section != "nearby" {
			sub = fmt.Sprintf("%d results", len(shown))
			if len(shown) == 1 {
				sub = "1 result"
			}
		}
		titleBlock.Child(el.Text(sub).TextSize(12).TextColor(colMuted).MaxLines(1))
	}

	padL, padR := 18+l.a.safeLeft, 18+l.a.safeRight
	phoneLandscape := l.a.isPhoneLandscape(width, height)

	body := el.Div().ID("library-content").Name("Connection list").H(el.Dp(0)).Grow().ScrollY().
		Pl(padL).Pr(padR).Pb(86 + l.a.safeBottom).Gap(12)
	var topPad float32
	if !l.a.desktop {
		var header *el.DivEl
		if phoneLandscape {
			// Landscape: compact single-row frosted bar; top-right buttons stay at
			// physical right edge above the Dynamic Island, while cards clear safeLeft/safeRight.
			spacerW := float32(84)
			if len(l.a.store.Tunnels()) > 0 {
				spacerW = 130
			}
			header = frostedBar(
				el.Div().Name("Connection header").NoShrink().
					Pt(max(12, l.a.safeTop+8)).Pb(10).Px(22).Row().Items(el.Center).Child(
					el.Div().W(el.Dp(spacerW)).NoShrink(),
					el.Div().Grow().Center().Child(el.Text("Mirage").Name("Connection section title").TextSize(17).Bold().MaxLines(1)),
					rightActions,
				), activeDarkTheme,
			)
			topPad = max(12, l.a.safeTop+8) + 48
		} else {
			// Portrait: frosted native Liquid Glass header matching Apple Weather.
			header = frostedBar(
				el.Div().Name("Connection header").NoShrink().
					Pt(10+l.a.safeTop).Px(18).Pb(10).Row().Items(el.Center).Gap(10).Child(
					titleBlock,
					rightActions,
				), activeDarkTheme,
			)
			topPad = 80 + l.a.safeTop
			if len(conns) > 0 || l.section != "" {
				topPad = 94 + l.a.safeTop
			}
		}
		header.OnScroll(el.ScrollRange{Min: -1, Max: 1}, el.ScrollRange{Min: -1, Max: 1}, func(el.ScrollEvent) {})
		body.Pt(topPad)
		if cx.Focused("search") || nativefield.Focused("search") {
			titleBlock.OnClick(func() { l.dismissSearch(cx) })
		}

		// Unified bottom floating Liquid Glass search pill in BOTH portrait and landscape
		// (matching iOS 26 Apple Weather for effortless thumb reach and consistent UX).
		searchWrap := el.Div().Grow().W(el.Dp(0)).Child(l.search(cx, false))
		if phoneLandscape {
			searchW := min(420, max(220, width-padL-padR-48))
			searchWrap = el.Div().W(el.Dp(searchW)).Child(l.search(cx, false))
		}
		bottomDock := el.Div().Absolute().Bottom(12 + l.a.safeBottom).Left(padL).Right(padR).
			Row().Items(el.Center).Center().Gap(10).Child(searchWrap)
		if sessions := l.a.allSessions(); len(sessions) > 0 {
			label := "Resume"
			if len(sessions) > 1 {
				label = fmt.Sprintf("%d Active", len(sessions))
			}
			bottomDock.Child(regularGlass(control().Name("Return to active session").Row().Items(el.Center).Gap(6).H(el.Dp(48)).Px(16).Rounded(24)).
				NoShrink().CursorPointer().OnClick(func() {
				if len(sessions) == 1 {
					l.a.selectSession(sessions[0])
					return
				}
				l.a.openSessionPicker()
			}).Child(
				el.Div().Size(el.Dp(7)).Rounded(3.5).Bg(colOnline),
				el.Text(label).TextSize(13).Medium(),
			))
		}
		page.Child(body, header.Absolute().Top(0).Left(0).Right(0), bottomDock)
	} else {
		header := el.Div().Name("Connection header").NoShrink().Pt(10).Px(18).Pb(8).Gap(10).Child(
			el.Div().Row().Items(el.Center).Gap(10).MinH(el.Dp(42)).Child(
				titleBlock,
				rightActions,
			),
			l.search(cx, false),
		)
		page.Child(header, body)
	}

	bodyContent := body
	if !l.a.desktop && (cx.Focused("search") || nativefield.Focused("search")) {
		minContentH := max(float32(0), height-topPad-(86+l.a.safeBottom))
		wrap := el.Div().MinH(el.Dp(minContentH)).Gap(12).Child(
			el.Div().Name("Dismiss search").Absolute().Top(0).Bottom(0).Left(0).Right(0).OnClick(func() { l.dismissSearch(cx) }),
		)
		body.Child(wrap)
		bodyContent = wrap
	}
	if s := l.a.status; s != "" {
		bodyContent.Child(l.statusBanner(cx, s))
	}
	l.populateDevices(cx, bodyContent, conns, shown, activeIDs, false)
	if l.a.desktop {
		if pill := l.floatingActiveSessionPill(cx, false); pill != nil {
			page.Child(pill)
		}
	}
	return page
}

func summarizeStatusDetail(detail string) string {
	lower := strings.ToLower(detail)
	switch {
	case strings.Contains(lower, "connection refused"):
		return "Connection refused"
	case strings.Contains(lower, "i/o timeout"), strings.Contains(lower, "timed out"):
		return "Timed out"
	case strings.Contains(lower, "no route to host"), strings.Contains(lower, "network is unreachable"), strings.Contains(lower, "host is down"):
		return "Host unreachable"
	case strings.Contains(lower, "no such host"):
		return "Host not found"
	case strings.Contains(lower, "eof"), strings.Contains(lower, "broken pipe"), strings.Contains(lower, "reset by peer"):
		return "Connection closed"
	case strings.Contains(lower, "auth"), strings.Contains(lower, "password"), strings.Contains(lower, "credentials"):
		return "Check username or password"
	}
	return detail
}

func splitStatusMessage(message string) (title, detail string) {
	message = strings.TrimSpace(message)
	if head, rest, ok := strings.Cut(message, "\n"); ok {
		return strings.TrimSpace(head), summarizeStatusDetail(strings.TrimSpace(rest))
	}
	if head, rest, ok := strings.Cut(message, ": "); ok && len(head) > 0 && len(head) <= 64 {
		return strings.TrimSpace(head), summarizeStatusDetail(strings.TrimSpace(rest))
	}
	return message, ""
}

func (l *library) statusBanner(cx *el.Context, message string) el.Element {
	title, detail := splitStatusMessage(message)
	neutral := strings.HasPrefix(message, "Reconnecting") || strings.HasPrefix(message, "Connection paused")
	dotCol := colStatusInk
	if neutral {
		dotCol = colAccent
	}

	textCol := el.Div().Grow().W(el.Dp(0)).Gap(1).Child(
		el.Text(title).TextSize(13.5).Medium().TextColor(colInk).MaxLines(1),
	)
	if detail != "" {
		textCol.Child(el.Text(detail).TextSize(12).TextColor(colMuted).MaxLines(1))
	}

	dismiss := control().ID("dismiss-status").Name("Dismiss message").Size(el.Dp(28)).NoShrink().Rounded(14).
		Center().CursorPointer().OnClick(func() { l.a.status = "" }).
		Child(icon(cx, "close", 13, colMuted))

	card := el.Div().Row().Items(el.Center).Gap(10).Pl(14).Pr(10).Py(10).Rounded(16).
		Bg(colSurface).Shadow(theme.ElevationSm)
	if activeDarkTheme {
		card.Border(1, colDivider)
	}
	return card.Child(
		el.Div().Size(el.Dp(7)).NoShrink().Rounded(3.5).Bg(dotCol),
		textCol,
		dismiss,
	)
}

// machineDashboard groups the selected computer, its sessions and its saved preferences.
func (l *library) machineDashboard(cx *el.Context, c connection.Profile, active bool) el.Element {
	badge := protoBadge[c.Proto]
	endpoint := c.Host
	if c.User != "" {
		endpoint = c.User + "@" + c.Host
	}
	eyebrow := strings.ToUpper(protoLabel[c.Proto])
	if c.Favorite {
		eyebrow = "FAVORITE · " + eyebrow
	}
	statusLine, statusBg, statusInk := "Ready to connect", colField, colMuted
	if active {
		statusLine = "Connected now"
		if activeDarkTheme {
			statusBg, statusInk = theme.RGB(0x163122), theme.RGB(0x6EE096)
		} else {
			statusBg, statusInk = theme.RGB(0xE6F6EC), theme.RGB(0x1B7339)
		}
	} else if !c.LastUsed.IsZero() {
		statusLine = "Last connected " + sinceText(c.LastUsed)
	}

	heroID := "card-" + c.ID
	width, _ := cx.ViewportSize()
	// AppShell supplies a viewport already narrowed to the detail pane.
	if !l.a.useLibraryShell() && l.a.splitLibrary(width) {
		width -= l.sidebarMotion.Get()
	}
	ctaRow := el.Div().Row().Wrap().Items(el.Center).Gap(10).Pt(8)
	if c.Proto == connection.ProtocolSSH {
		primaryLabel, temporaryLabel := "New Persistent Session", "New Temporary Session"
		if width < 600 {
			primaryLabel, temporaryLabel = "New Persistent", "New Temporary"
		}
		if active {
			primaryLabel = "Resume Terminal"
		}
		ctaRow.Child(
			primaryButton(control().Name("Connect to "+c.Title()).Row().Items(el.Center).Center().Gap(7).H(el.Dp(42)).Px(20).Rounded(21)).
				CursorPointer().OnClick(func() {
				if active {
					l.a.openOrSelectSession(c)
					return
				}
				l.a.openChosenSSHTab(c, "new", "")
			}).Child(icon(cx, "terminal", 16, colWhite), el.Text(primaryLabel).TextSize(14).Medium()),
			secondaryButton(control().Name("Temporary SSH shell").H(el.Dp(42)).Px(16).Rounded(21)).Center().CursorPointer().
				OnClick(func() { l.a.openChosenSSHTab(c, "plain", "") }).Child(el.Text(temporaryLabel).TextSize(13).Medium()),
			secondaryButton(control().ID("card-more-"+c.ID).Name("Options for "+c.Title()).Size(el.Dp(42)).Rounded(21)).Center().CursorPointer().
				OnClick(func() { l.menuAnchor = "card-more-" + c.ID }).Child(icon(cx, "more", 17, colInk)),
		)
	} else {
		primaryLabel := "Connect"
		if active {
			primaryLabel = "Resume"
		}
		ctaRow.Child(
			primaryButton(control().Name("Connect to "+c.Title()).Row().Items(el.Center).Center().Gap(7).H(el.Dp(42)).Px(24).Rounded(21)).
				CursorPointer().OnClick(func() {
				if active {
					l.a.openOrSelectSession(c)
					return
				}
				l.a.connect(c)
			}).Child(icon(cx, protoIcon(c.Proto), 16, colWhite), el.Text(primaryLabel).TextSize(14).Medium()),
			secondaryButton(control().ID("card-more-"+c.ID).Name("Options for "+c.Title()).Size(el.Dp(42)).Rounded(21)).Center().CursorPointer().
				OnClick(func() { l.menuAnchor = "card-more-" + c.ID }).Child(icon(cx, "more", 17, colInk)),
		)
	}

	statusPill := el.Div().Row().Items(el.Center).Gap(5).Px(10).Py(4).Rounded(12).Bg(statusBg).Child(
		el.Div().Size(el.Dp(6)).Rounded(3).Bg(statusInk),
		el.Text(statusLine).TextSize(12).Medium().TextColor(statusInk),
	)

	identity := el.Div().Grow().W(el.Dp(0)).Gap(4).Child(
		el.Text(eyebrow).TextSize(12).Medium().TextColor(colMuted),
		el.Text(c.Title()).Name("Connection section title").TextSize(28).Bold().MaxLines(1),
		connectionValue(endpoint).TextSize(14).TextColor(colMuted).MaxLines(1),
	)
	heading := el.Div().Row().Items(el.Center).Gap(16).Child(
		el.Div().Size(el.Dp(60)).NoShrink().Rounded(17).Bg(theme.RGB(badge[1])).Center().Child(icon(cx, protoIcon(c.Proto), 30, theme.RGB(badge[0]))),
		identity,
	)
	hero := el.Div().ID(heroID).Pt(6).Pb(6).Gap(10).Child(heading)
	if width >= 600 {
		heading.Child(statusPill)
	} else {
		hero.Child(el.Div().Row().Child(statusPill))
	}
	hero.Child(ctaRow)
	if l.menuAnchor == "card-more-"+c.ID {
		cx.Overlay("card-menu", el.Anchored(l.menuAnchor, l.cardMenu(c)).OnDismiss(func() { l.menuAnchor = "" }))
	}

	dash := el.Div().Gap(16).MaxW(el.Dp(dashboardMaxWidth)).Child(hero)
	var sidePreview el.Element
	if c.Proto == connection.ProtocolSSH {
		dash.Child(l.sshDashboardModule(cx, c))
	} else {
		preview, ratio := l.previewDashboardModule(cx, c, active)
		// Squarer screens fit beside the two stacked information cards.
		if ratio > 0 && ratio < 1.5 && width >= 784 {
			sidePreview = preview
		} else {
			// Reserve space for the heading, actions and information row.
			// On short windows favour a readable preview and allow scrolling.
			if ratio > 0 {
				_, height := cx.ViewportSize()
				dash.MaxW(el.Dp(min(dashboardMaxWidth, max(620, (height-430)*ratio))))
			}
			dash.Child(preview)
		}
	}

	quality := c.Quality
	if quality == "" {
		quality = "Auto"
	} else {
		quality = strings.ToUpper(quality[:1]) + quality[1:]
	}
	tunnelLabel := "Direct"
	if c.Tunnel != "" {
		tunnelLabel = "WireGuard"
		for _, t := range l.a.store.Tunnels() {
			if t.ID == c.Tunnel && t.Name != "" {
				tunnelLabel = t.Name
				break
			}
		}
	}
	clipLabel := "Off"
	if c.Clip {
		clipLabel = "On"
	}
	bentoRows := func(pairs ...[2]string) []el.Element {
		out := make([]el.Element, 0, len(pairs)*2)
		for i, pair := range pairs {
			if i > 0 {
				out = append(out, el.Div().H(el.Dp(1)).Bg(colDivider))
			}
			out = append(out, el.Div().Row().Items(el.Center).Py(9).Gap(8).Child(
				el.Text(pair[0]).TextSize(14).TextColor(colMuted).Grow().NoShrink(),
				el.Text(pair[1]).TextSize(14).Medium().MaxLines(1),
			))
		}
		return out
	}
	connTile := el.Div().Rounded(20).Bg(colSurface).Px(16).Pt(14).Pb(6)
	if activeDarkTheme {
		connTile.Border(1, colDivider)
	}
	connTile.Child(
		el.Div().Row().Items(el.Center).Gap(6).Pb(6).Child(
			icon(cx, "info", 13, colMuted),
			el.Text("Connection").TextSize(16).Medium().TextColor(colInk),
		),
	)
	connTile.Child(bentoRows([2]string{"Host", c.Host}, [2]string{"Protocol", protoLabel[c.Proto]}, [2]string{"Network", tunnelLabel})...)

	prefsTile := el.Div().Rounded(20).Bg(colSurface).Px(16).Pt(14).Pb(6)
	if activeDarkTheme {
		prefsTile.Border(1, colDivider)
	}
	prefsTile.Child(
		el.Div().Row().Items(el.Center).Gap(6).Pb(6).Child(
			icon(cx, "settings", 13, colMuted),
			el.Text("Preferences").TextSize(16).Medium().TextColor(colInk),
		),
	)
	if c.Proto == connection.ProtocolSSH {
		mode := "Standard"
		if c.SSHKeepSession {
			mode = "Persistent"
		}
		prefsTile.Child(bentoRows([2]string{"Username", c.User}, [2]string{"Session", mode}, [2]string{"Saved Password", boolLabel(c.Remember)})...)
	} else {
		prefsTile.Child(bentoRows([2]string{"Quality", quality}, [2]string{"Clipboard", clipLabel}, [2]string{"Saved Password", boolLabel(c.Remember)})...)
	}

	columns := 2
	if width < 600 {
		columns = 1
	}
	if sidePreview != nil {
		dash.Child(el.Div().Row().Items(el.Center).Gap(16).Child(
			el.Div().W(el.Dp(0)).Grow().Child(sidePreview),
			el.Div().W(el.Dp(286)).Gap(16).Child(connTile, prefsTile)))
	} else {
		dash.Child(el.Div().Grid(columns).Gap(16).Child(connTile, prefsTile))
	}
	progress := l.selectionProgress(cx)
	return el.Div().Center().Child(dash.Opacity(0.4+0.6*progress).Translate(0, 10*(1-progress)))
}

func boolLabel(v bool) string {
	if v {
		return "Yes"
	}
	return "No"
}

func (l *library) previewDashboardModule(cx *el.Context, c connection.Profile, active bool) (el.Element, float32) {
	openCard := func() {
		if active {
			l.a.openOrSelectSession(c)
			return
		}
		l.a.connect(c)
	}
	preview := control().Name("Open preview of " + c.Title()).Rounded(16).CursorPointer().OnClick(openCard)
	img := l.a.store.ThumbnailAsync(c.ID, func() { core.Update(func() {}) })
	if img == nil || img.Bounds().Empty() {
		return preview.H(el.Dp(128)).Bg(colSurface).Center().Gap(8).Child(
			icon(cx, protoIcon(c.Proto), 30, colMuted),
			el.Text("Connect to see a screen preview").TextSize(13).TextColor(colMuted),
		), 0
	}

	// Let the image determine the height. Limit portrait desktops to the
	// visible area without stretching or cropping their menu bar and dock.
	_, height := cx.ViewportSize()
	ratio := float32(img.Bounds().Dx()) / float32(img.Bounds().Dy())
	maxWidth := min(float32(dashboardMaxWidth), max(300, height-240)*ratio)
	return preview.WFull().MaxW(el.Dp(maxWidth)).Self(el.Center).Child(
		kit.Image(img, "Preview of "+c.Title()).Width(maxWidth).Rounded(10).Render(cx),
	), ratio
}

func (l *library) sshDashboardModule(cx *el.Context, c connection.Profile) el.Element {
	module := el.Div().Rounded(20).Bg(colSurface).P(16).Gap(10)
	if activeDarkTheme {
		module.Border(1, colDivider)
	}
	module.Child(
		el.Div().Row().Items(el.Center).Gap(6).Child(
			icon(cx, "sessions", 13, colMuted),
			el.Text("Remote Sessions").TextSize(16).Medium().TextColor(colInk).Grow(),
			control().Name("Browse remote sessions").Px(8).Py(4).Rounded(8).CursorPointer().OnClick(func() {
				host := c
				l.a.sshNewTab = true
				l.a.sshNewTabHost = &host
				l.a.loadSSHSessionDetails()
			}).Child(el.Text("Manage ›").TextSize(14).Medium().TextColor(colAccent)),
		),
	)
	var rows []el.Element
	for _, tab := range l.a.sshTabList() {
		if tab.conn.Host == c.Host && tab.conn.User == c.User && tab.conn.Tunnel == c.Tunnel && tab.sshEnded == "" {
			s := tab
			title, dir := s.terminalTabDetails()
			if title == "" {
				title = s.conn.Title()
			}
			rows = append(rows, control().Row().Items(el.Center).Gap(10).Px(12).Py(10).Rounded(12).Bg(colEditor).CursorPointer().
				OnClick(func() { l.a.activateSSHTab(s) }).Child(
				el.Div().Size(el.Dp(8)).Rounded(4).Bg(l.a.sessionColor(s)),
				el.Div().Grow().Gap(2).Child(
					el.Text(title).TextSize(14).Medium().MaxLines(1),
					el.Text(dir).TextSize(13).Mono().TextColor(colMuted).MaxLines(1),
				),
				el.Text("Open ›").TextSize(14).Medium().TextColor(colAccent),
			))
		}
	}
	if len(rows) == 0 && c.SSHSession != "" {
		rows = append(rows, control().Row().Items(el.Center).Gap(10).Px(12).Py(10).Rounded(12).Bg(colEditor).CursorPointer().
			OnClick(func() { l.a.openChosenSSHTab(c, "resume", c.SSHSession) }).Child(
			el.Div().Size(el.Dp(8)).Rounded(4).Bg(colOffline),
			el.Div().Grow().Gap(2).Child(
				el.Text("Last persistent session").TextSize(15).Medium().MaxLines(1),
				el.Text(c.SSHSession).TextSize(13).Mono().TextColor(colMuted).MaxLines(1),
			),
			el.Text("Resume ›").TextSize(14).Medium().TextColor(colAccent),
		))
	}
	if len(rows) == 0 {
		module.Child(el.Div().Px(12).Py(14).Rounded(12).Bg(colEditor).Center().Child(
			el.Text("No active terminals on this host.").TextSize(12).TextColor(colMuted),
		))
	} else {
		module.Child(rows...)
	}
	return module
}

func (l *library) emptyDashboard(cx *el.Context, conns []connection.Profile) el.Element {
	title, subtitle := "No Saved Computers", "Connect to a desktop or SSH terminal."
	if l.section == "nearby" {
		title, subtitle = "Nearby Computers", "Available devices appear in the sidebar."
		if len(l.a.found) == 0 {
			subtitle = "Check that screen sharing or SSH is enabled on the other computer."
		}
	} else if strings.TrimSpace(l.query) != "" {
		title, subtitle = "No Matching Computers", "Try a different name, address or protocol."
	} else if len(conns) > 0 {
		title, subtitle = "No Matching Computers", "Select the All filter to see every computer."
	}
	empty := el.Div().Py(52).Center().Gap(10).Child(
		el.Div().Size(el.Dp(58)).Rounded(17).Bg(colField).Center().Child(icon(cx, "monitor", 28, colMuted)),
		el.Text(title).TextSize(19).Bold().TextColor(colInk).Center(),
		el.Text(subtitle).TextSize(14).TextColor(colMuted).TextAlign(el.Center).MaxW(el.Dp(300)),
	)
	if strings.TrimSpace(l.query) == "" && l.section != "nearby" {
		empty.Child(el.Div().Pt(6).Child(primaryButton(control().Name("Create connection").H(el.Dp(44)).Rounded(22).Px(18).Row().Items(el.Center).Gap(8)).
			CursorPointer().OnClick(func() { l.a.openEditor(connection.Profile{}) }).Child(icon(cx, "plus", 16, colWhite), el.Text("New Connection").TextSize(15).Medium())))
	}
	return empty
}

// frostedBar gives pinned navigation headers a smooth, progressive frosted
// backdrop with a soft feathered lower edge (no hard horizontal divider line)
// so scrolling cards dissolve gently behind the title and action buttons.
func frostedBar(bar *el.DivEl, onDark bool) *el.DivEl {
	base := color.NRGBA{R: 244, G: 245, B: 248, A: 255}
	if onDark {
		base = color.NRGBA{R: 16, G: 18, B: 22, A: 255}
	}
	if nativeGlassActive() {
		tint := base
		tint.A = 200
		surfaceGlass(bar, tint)
	} else {
		bg := base
		bg.A = 236
		bar.Bg(bg)
	}
	// Smooth 16dp progressive feather below the bar instead of a hard seam.
	alphas := [4]uint8{180, 115, 55, 18}
	skirt := el.Div().Absolute().Left(0).Right(0).Bottom(-16)
	for _, a := range alphas {
		c := base
		c.A = a
		skirt.Child(el.Div().H(el.Dp(4)).Bg(c))
	}
	return bar.Child(skirt)
}

func (l *library) emptyNearby(cx *el.Context) el.Element {
	return el.Div().Py(64).Center().Gap(10).Child(
		icon(cx, "nearby", 30, colMuted),
		el.Text("No Nearby Devices").TextSize(16).Medium().TextColor(colInk),
		el.Text("Discover computers sharing a desktop or SSH on your local network.").TextSize(14).TextColor(colMuted).TextAlign(el.Center).MaxW(el.Dp(300)),
		control().ID("nearby-scan").Name("Scan Nearby").H(el.Dp(36)).Px(16).Rounded(18).
			Bg(colAccent).TextColor(colWhite).Center().CursorPointer().
			OnClick(l.a.scan).Child(el.Text("Scan Nearby").TextSize(13).Medium()),
	)
}

func (l *library) floatingActiveSessionPill(cx *el.Context, showingDetail bool) el.Element {
	sessions := l.a.allSessions()
	if len(sessions) == 0 || (showingDetail && len(sessions) == 1 && l.selectedID != "" && sessions[0].conn.ID == l.selectedID) {
		return nil
	}
	label, action := sessions[0].conn.Title(), "Resume ›"
	if len(sessions) > 1 {
		label, action = fmt.Sprintf("%d Active Sessions", len(sessions)), "Switch ›"
	}
	pill := regularGlass(control().Name("Return to active session").Row().Items(el.Center).Gap(8).H(el.Dp(42)).Px(16).Rounded(21)).
		CursorPointer().OnClick(func() {
		if len(sessions) == 1 {
			l.a.selectSession(sessions[0])
			return
		}
		l.a.openSessionPicker()
	}).Child(
		el.Div().Size(el.Dp(8)).Rounded(4).Bg(colOnline),
		el.Text(label).TextSize(13).Medium().MaxLines(1).MaxW(el.Dp(160)),
		el.Text(action).TextSize(13).Medium().TextColor(colAccent),
	)
	return el.Div().Absolute().Bottom(18 + l.a.safeBottom).Left(0).Right(0).Center().Child(pill)
}

func (l *library) cardMenu(c connection.Profile) el.Element {
	row := func(id, label string, danger bool, fn func()) el.Element {
		fg := colInk
		if danger {
			fg = theme.RGB(0xFF3B30)
		}
		return control().ID(id).H(el.Dp(44)).Px(16).Row().Items(el.Center).TextColor(fg).CursorPointer().Name(label).
			Hover(func(s *el.Style) { s.Bg(colEditor) }).
			OnClick(func() { l.menuAnchor = ""; fn() }).Child(el.Text(label).TextSize(15))
	}
	favorite := "Add to Favorites"
	if c.Favorite {
		favorite = "Remove from Favorites"
	}
	return el.Div().W(el.Dp(220)).Py(6).Rounded(14).Bg(colSurface).Border(1, colLine).Shadow(theme.ElevationMd).Child(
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
		el.Div().H(el.Dp(1)).Mx(12).Bg(colDivider),
		row("menu-delete", "Delete", true, func() { l.a.deleting = &c }),
	)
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
