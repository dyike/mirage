package ui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/connection"
)

const sshTabHeight = 40
const sshTabWidth = 144

// Membership, rather than foreground focus, owns an SSH connection's lifetime.
func (a *App) hasSSHTab(s *sessionView) bool {
	return s != nil && (slices.Contains(a.sshTabs, s) || len(a.sshTabs) == 0 && a.sess == s && s.conn.Proto == connection.ProtocolSSH)
}
func (a *App) sshTabList() []*sessionView {
	if len(a.sshTabs) == 0 && a.sess != nil && a.sess.conn.Proto == connection.ProtocolSSH {
		return []*sessionView{a.sess}
	}
	return a.sshTabs
}
func (a *App) addSSHTab(s *sessionView) {
	a.trackSession(s)
	if a.sess != nil && a.sess.conn.Proto == connection.ProtocolSSH && !slices.Contains(a.sshTabs, a.sess) {
		a.sshTabs = append(a.sshTabs, a.sess)
	}
	a.sshTabSequence++
	s.sshTabID = a.sshTabSequence
	a.sshTabs = append(a.sshTabs, s)
	a.activateSSHTab(s)
}
func (a *App) activateSSHTab(s *sessionView) {
	if !a.hasSSHTab(s) {
		return
	}
	if old := a.sess; old != nil && old != s && old.terminalView != nil {
		old.terminalView.ime = terminalIME{}
		old.terminalView.focused = false
		old.terminalView.ctrl = false
	}
	a.selectSession(s)
	a.sshRevealTab = true
	a.certificate = s.sshIdentity
	if a.lib != nil {
		a.lib.sessionTarget = nil
	}
	if a.keyboardCapture != nil {
		a.keyboardCapture(false)
	}
}
func (a *App) closeSSHTab(s *sessionView) {
	if !a.hasSSHTab(s) {
		return
	}
	a.forgetSession(s)
	defer a.selectRemainingSession()
	tabs := a.sshTabList()
	index := slices.Index(tabs, s)
	if index < 0 {
		return
	}
	a.sshTabs = append(append([]*sessionView(nil), tabs[:index]...), tabs[index+1:]...)
	if a.sess == s {
		a.sess = nil
		if len(a.sshTabs) > 0 {
			a.activateSSHTab(a.sshTabs[min(index, len(a.sshTabs)-1)])
		}
	}
	if s.sshIdentity != nil {
		s.sshIdentity.resolve(false)
	}
	if a.certificate != nil && a.certificate.s == s {
		a.certificate.resolve(false)
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.terminal != nil {
		go s.terminal.Close()
	}
	s.password = ""
	a.updateKeepAlive()
}
func (a *App) closeSSHTabs() {
	for _, s := range append([]*sessionView(nil), a.sshTabList()...) {
		a.closeSSHTab(s)
	}
}
func (a *App) finishSSHTab(s *sessionView, message string) {
	if !a.hasSSHTab(s) {
		return
	}
	s.connecting = false
	if s.sshEnded == "" {
		s.sshEnded = message
	}
	if s.sshIdentity != nil {
		s.sshIdentity.resolve(false)
	}
	a.updateKeepAlive()
}
func (s *sessionView) reconnectSSH() {
	a, profile, password := s.a, s.conn, s.password
	a.closeSSHTab(s)
	a.dial(profile, password)
}
func (a *App) sessionTabBar(cx *el.Context, available float32) el.Element {
	if s := a.sess; s != nil && s.terminal != nil && s.conn.SSHKeepSession {
		if s.sshMetadataAt.IsZero() {
			s.refreshSSHMetadata()
		}
		cx.Poll(&s.sshMetadataAt, 10*time.Second, func() bool { s.refreshSSHMetadata(); return false })
	}
	tabs := a.sshTabList()
	unified := a.unifiedNavigation()
	colors := a.navigationColors()
	stripName, addName := "SSH tabs", "New SSH tab"
	if unified {
		tabs = a.allSessions()
		stripName, addName = "Session tabs", "New session"
	}
	tabWidth := float32(sshTabWidth)
	if unified {
		tabWidth = min(172, max(48, available-46))
	}
	// A sidebar transition can narrow the viewport after the tab was selected.
	if unified || a.sshRevealTab {
		_, viewport, _ := cx.ScrollStateX("ssh-tab-scroll")
		if viewport > 0 && (a.sshRevealTab || viewport != a.tabViewportWidth) {
			left := float32(max(0, slices.Index(tabs, a.sess))) * (tabWidth + 4)
			cx.ScrollIntoViewX("ssh-tab-scroll", left, left+tabWidth)
			a.sshRevealTab = false
			a.tabViewportWidth = viewport
		}
	}
	row := el.Div().Row().Items(el.Center).Gap(4).NoShrink()
	for i, s := range tabs {
		label := fmt.Sprintf("%d · %s", i+1, s.conn.Title())
		if s.conn.SSHKeepSession {
			label += " · " + s.conn.SSHSession
		}
		if s.connecting {
			label += " · Connecting"
		}
		if s.sshIdentity != nil {
			label += " · Verify host"
		}
		if s.sshEnded != "" {
			label += " · Ended"
		}
		active := a.sess == s
		fill, border, _, _ := nativeSelectionColors(active, !unified)
		tab := el.Div().Row().Items(el.Center).NoShrink().W(el.Dp(tabWidth)).Rounded(7).Bg(fill)
		if active {
			tab.Border(1, border)
		} else {
			tab.Bg(colors.field).Border(1, colors.divider).Hover(func(style *el.Style) { style.Bg(colors.selected) })
		}
		id := fmt.Sprint("ssh-tab-", s.sshTabID)
		name := "SSH tab: " + label
		if unified {
			if !isSSHSession(s) {
				name = "Session tab: " + s.conn.Title()
				id = fmt.Sprintf("desktop-tab-%p", s)
			}
		}
		title, directory := s.terminalTabDetails()
		caption, busy := terminalTabActivity(title)
		if caption == "" {
			caption = s.conn.Title()
		}
		heading := el.Div().Row().Items(el.Center).Gap(5)
		if unified {
			caption = shortSSHTabTitle(caption, s.conn.Title())
			if !isSSHSession(s) {
				caption = s.conn.Title()
			}
		}
		if busy && isSSHSession(s) {
			heading.Child(kit.Spinner().Size(12).Label("").Color(colors.ink).Render(cx))
		} else if unified && !s.connecting && s.sshEnded == "" {
			heading.Child(icon(cx, protoIcon(s.conn.Proto), 14, colors.ink))
		} else {
			dotCol := a.sessionColor(s)
			if s.connecting || s.sshEnded != "" {
				dotCol = colOffline
			}
			heading.Child(el.Div().Size(el.Dp(6)).NoShrink().Rounded(3).Bg(dotCol))
		}
		labelText := el.Text(caption).TextSize(13).Medium().MaxLines(1)
		if active {
			labelText.Bold()
		}
		heading.Child(labelText)
		face := el.Div().Child(heading)
		if directory != "" && !unified {
			face.Child(el.Text(compactTerminalDirectory(directory)).TextSize(10).TextColor(colors.muted).MaxLines(1))
		}
		tab.Child(control().ID(id).Name(name).Selected(a.sess == s).W(el.Dp(0)).Grow().H(el.Dp(32)).Px(8).Center().CursorPointer().OnClick(func() {
			if isSSHSession(s) {
				a.activateSSHTab(s)
			} else {
				a.selectSession(s)
			}
		}).Child(face),
			control().ID(id+"-close").Name("Close "+name).W(el.Dp(24)).NoShrink().H(el.Dp(32)).Center().CursorPointer().OnClick(func() { a.closeSession(s) }).Child(icon(cx, "close", 13, colors.muted)))
		row.Child(tab)
	}
	// Keep the add button beside short tab lists and outside the scrollable strip.
	add := colors.toolButton(cx, "ssh-new-tab", addName, "plus", false, func() { a.sshNewTabHost = nil; a.sshNewTab = true })
	tabsWidth := float32(len(tabs)) * (tabWidth + 4)
	strip := el.Div().Name(stripName).Row().Items(el.Center).Gap(4).NoShrink().H(el.Dp(sshTabHeight)).P(3).Bg(colors.bar).TextColor(colors.ink).Child(
		el.Div().ID("ssh-tab-scroll").W(el.Dp(0)).Grow().MaxW(el.Dp(tabsWidth)).ScrollX().Scrollbars(el.ScrollbarHidden).Child(row), add,
	)
	if unified {
		strip.H(el.Dp(kit.TitleBarHeight)).Py(2).W(el.Dp(min(available, tabsWidth+46))).Bg(color.NRGBA{})
	}
	return strip
}
func (a *App) sshNewTabDialog(cx *el.Context) el.Element {
	w, h := cx.ViewportSize()
	if a.sshNewTabHost != nil {
		return a.sshNewTabModeDialog(cx)
	}
	list := el.Div().ScrollY().MaxH(el.Dp(max(100, h-220))).Px(16).Pt(14).Pb(14).Gap(8)
	count := 0
	for _, c := range a.store.List() {
		count++
		host := c
		colors, ok := protoBadge[c.Proto]
		if !ok {
			colors = protoBadge[connection.ProtocolVNC]
		}
		endpoint := c.Host
		if c.User != "" {
			endpoint = c.User + "@" + c.Host
		}
		name := "Open connection: " + c.Title()
		if c.Proto == connection.ProtocolSSH {
			name = "Open SSH host: " + c.Title()
		}
		list.Child(control().Name(name).NoShrink().Row().Items(el.Center).Gap(12).Rounded(16).Px(14).Py(12).Bg(colSurface).Border(1, colDivider).CursorPointer().
			OnClick(func() {
				if host.Proto == connection.ProtocolSSH {
					a.sshNewTabHost = &host
					a.loadSSHSessionDetails()
					return
				}
				a.sshNewTab = false
				a.sshNewTabHost = nil
				a.openOrSelectSession(host)
			}).Child(
			el.Div().Size(el.Dp(38)).NoShrink().Rounded(11).Bg(theme.RGB(colors[1])).Center().Child(icon(cx, protoIcon(c.Proto), 18, theme.RGB(colors[0]))),
			el.Div().Grow().Gap(2).Child(
				el.Text(c.Title()).TextSize(15).Medium().MaxLines(1),
				el.Text(endpoint+" · "+shortProtoLabel(c.Proto)).TextSize(12).Mono().TextColor(colMuted).MaxLines(1),
			),
			icon(cx, "hide-toolbar-right", 16, colMuted),
		))
	}
	if count == 0 {
		list.Child(el.Div().P(20).Rounded(16).Bg(colSurface).Border(1, colDivider).Center().Gap(6).Child(
			icon(cx, "monitor", 24, colMuted),
			el.Text("No saved computers yet").TextSize(14).Medium(),
			el.Text("Add a connection to open a new session.").TextSize(12).TextColor(colMuted),
		))
	}
	header := el.Div().Row().Items(el.Center).Gap(10).Px(16).Pt(16).Pb(14).Child(
		el.Div().Grow().Gap(2).Child(
			el.Text("New session").TextSize(18).Bold().MaxLines(1),
			el.Text("Choose a computer").TextSize(12).TextColor(colMuted).MaxLines(1),
		),
		regularGlass(control().Name("Cancel new SSH tab").Size(el.Dp(40)).NoShrink().Rounded(20)).Center().CursorPointer().
			OnClick(func() { a.sshNewTab = false }).Child(iconBold(cx, "close", 18, colInk)),
	)
	newProto := ""
	if a.sess != nil && a.sess.conn.Proto == connection.ProtocolSSH {
		newProto = connection.ProtocolSSH
	}
	footer := el.Div().Px(16).Py(12).Child(
		primaryButton(control().Name("Add SSH connection").Row().Items(el.Center).Center().Gap(6).P(12).Rounded(14).CursorPointer()).
			OnClick(func() { a.sshNewTab = false; a.openEditor(connection.Profile{Proto: newProto}) }).Child(
			icon(cx, "plus", 16, colWhite),
			el.Text("Add connection").TextSize(14).Medium(),
		),
	)
	card := el.Div().Name("New SSH tab dialog").W(el.Dp(min(460, w-28))).MaxH(el.Dp(h - 28)).Rounded(26).Bg(colEditor).TextColor(colInk).Shadow(theme.ElevationLg)
	if activeDarkTheme {
		card.Border(1, colDivider)
	}
	return card.Child(
		header,
		el.Div().H(el.Dp(1)).Bg(colDivider),
		list,
		el.Div().H(el.Dp(1)).Bg(colDivider),
		footer,
	)
}
func (s *sessionView) sshFailureView() el.Element {
	return el.Div().Grow().Bg(colChrome).TextColor(colOnChrome).Center().P(24).Gap(16).Child(el.Text(s.conn.Title()).TextSize(20).Bold(), el.Text(s.sshEnded).TextSize(14),
		primaryButton(control().Name("Reconnect SSH tab").Px(20).Py(12).Rounded(12)).
			OnClick(s.reconnectSSH).Child(el.Text("Reconnect").TextSize(14).Medium()),
		control().Name("Close SSH tab").Px(20).Py(12).Rounded(12).Bg(colChromeKey).TextColor(colOnChrome).
			OnClick(func() { s.a.closeSSHTab(s) }).Child(el.Text("Close tab").TextSize(14)))
}

// A sessionView owns the resolved identity. Reconnect passes its profile back
// through dial, so clear the creation policy only on this runtime copy.
func sshConnectionForNewTab(c connection.Profile) connection.Profile {
	if c.Proto == connection.ProtocolSSH && c.SSHKeepSession && c.SSHNewSession {
		c.SSHSession = "mirage-" + connection.NewID()
		c.SSHNewSession = false
	}
	return c
}

func (a *App) openChosenSSHTab(c connection.Profile, mode, name string) {
	c.SSHKeepSession = mode != "plain"
	c.SSHNewSession = mode == "new"
	if mode == "resume" {
		c.SSHSession = name
	}
	a.sshNewTab, a.sshNewTabHost = false, nil
	a.connect(c)
}

func (a *App) sshNewTabModeDialog(cx *el.Context) el.Element {
	c := *a.sshNewTabHost
	w, h := cx.ViewportSize()
	compact := a.isPhoneLayout(w, h)

	names := []string{}
	if c.SSHSession != "" {
		names = append(names, c.SSHSession)
	}
	for _, tab := range a.sshTabList() {
		if tab.conn.Host == c.Host && tab.conn.User == c.User && tab.conn.Tunnel == c.Tunnel && tab.conn.SSHKeepSession && tab.sshEnded == "" && !slices.Contains(names, tab.conn.SSHSession) {
			names = append(names, tab.conn.SSHSession)
		}
	}
	for _, info := range a.sshSessionBrowser.items {
		if !slices.Contains(names, info.Name) {
			names = append(names, info.Name)
		}
	}

	actionBar := el.Div().Row().Items(el.Center).Gap(10).Child(
		primaryButton(control().Name("New persistent tab").Grow().H(el.Dp(44)).Px(16).Rounded(14).Row().Items(el.Center).Center().Gap(7)).
			CursorPointer().OnClick(func() { a.openChosenSSHTab(c, "new", "") }).Child(
			icon(cx, "plus", 16, colWhite),
			el.Text("New Session").TextSize(14).Medium(),
		),
		secondaryButton(control().Name("Ordinary SSH tab").NoShrink().H(el.Dp(44)).Px(16).Rounded(14).Row().Items(el.Center).Center().Gap(6)).
			CursorPointer().OnClick(func() { a.openChosenSSHTab(c, "plain", "") }).Child(
			icon(cx, "terminal", 15, colInk),
			el.Text("Temporary").TextSize(14).Medium(),
		),
	)

	note := el.Text("New sessions survive disconnect (24h idle limit) via ~/.mirage. Temporary shells close when the tab closes.").
		TextSize(12).TextColor(colMuted).Px(4)

	content := el.Div().Pl(18+a.safeLeft).Pr(18+a.safeRight).Pt(12).Pb(24+a.safeBottom).Gap(18).Child(
		actionBar,
		a.sshSessionCards(cx, c, names),
		note,
	)

	header := el.Div().NoShrink().Row().Items(el.Center).Gap(10).Px(16).Pt(8).Pb(12).Child(
		regularGlass(control().Name("Back to SSH hosts").Size(el.Dp(38)).NoShrink().Rounded(19)).Center().CursorPointer().
			OnClick(func() { a.sshNewTabHost = nil; a.sshSessionBrowser.pendingEnd = "" }).Child(icon(cx, "hide-toolbar-left", 17, colInk)),
		el.Div().Grow().Center().Gap(1).Child(
			el.Text(c.Title()).TextSize(17).Bold().MaxLines(1),
			el.Text(c.User+"@"+c.Host).TextSize(11.5).Mono().TextColor(colMuted).MaxLines(1),
		),
		regularGlass(control().Name("Cancel new SSH tab").Size(el.Dp(38)).NoShrink().Rounded(19)).Center().CursorPointer().
			OnClick(func() { a.sshNewTab = false; a.sshNewTabHost = nil; a.sshSessionBrowser.pendingEnd = "" }).Child(icon(cx, "close", 17, colInk)),
	)

	sheetW, sheetH := min(500, w-40), min(720, h-48)
	if compact {
		sheetW, sheetH = w, max(240, h-(a.safeTop+14))
	}
	dismissY := max(sheetH, 320)
	card := el.Div().ID("ssh-host-sheet").Name("New SSH tab mode dialog").W(el.Dp(sheetW)).H(el.Dp(sheetH)).Bg(colEditor).TextColor(colInk).
		Draggable(el.DragOptions{
			Axis:      el.DragVertical,
			Bounds:    &el.DragBounds{MinY: 0, MaxY: dismissY},
			Snap:      []el.DragPoint{{Y: 0}, {Y: dismissY}},
			Elastic:   0.08,
			Momentum:  true,
			Animation: el.Spring(380, 34),
			OnRelease: func(target el.DragPoint) {
				if target.Y > 0 {
					a.sshSessionBrowser.dismissing = true
				}
			},
		}).Child(
		el.Div().Pt(10).Pb(2).Center().NoShrink().Child(el.Div().W(el.Dp(36)).H(el.Dp(5)).Rounded(3).Bg(colLine)),
		header,
		el.Div().H(el.Dp(0)).Grow().ScrollY().Child(content),
	)
	if a.sshSessionBrowser.dismissing {
		cx.After(&a.sshSessionBrowser, 200*time.Millisecond, func() {
			a.sshSessionBrowser.dismissing = false
			a.sshNewTab = false
			a.sshNewTabHost = nil
			a.sshSessionBrowser.pendingEnd = ""
		})
	}
	if compact {
		card.RoundedCorners(26, 26, 0, 0)
		return el.Div().W(el.Dp(w)).H(el.Dp(h)).Child(
			control().Name("Dismiss SSH sheet").Grow().OnClick(func() { a.sshNewTab = false; a.sshNewTabHost = nil; a.sshSessionBrowser.pendingEnd = "" }),
			card,
		)
	}
	card.Rounded(24).Shadow(theme.ElevationLg)
	if activeDarkTheme {
		card.Border(1, colDivider)
	}
	return card
}

// CLI title animations and decorative emoji use glyphs unavailable in mobile UI
// fonts (which would otherwise render as tofu boxes). Recognize leading
// animation frames as a spinner, strip idle prefixes like Claude Code's "✳",
// and remove unrenderable emoji/format runes while leaving readable text intact.
func terminalTabActivity(title string) (string, bool) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return "", false
	}
	r, n := utf8.DecodeRuneInString(trimmed)
	if isTerminalBusySpinner(r) {
		rest := strings.TrimLeft(trimmed[n:], " \ufe0e\ufe0f\u200d")
		return sanitizeTerminalTitle(rest), true
	}
	if r == '✳' {
		rest := strings.TrimLeft(trimmed[n:], " \ufe0e\ufe0f\u200d")
		return sanitizeTerminalTitle(rest), false
	}
	return sanitizeTerminalTitle(trimmed), false
}

func isTerminalBusySpinner(r rune) bool {
	if r >= 0x2800 && r <= 0x28FF {
		return true
	}
	return strings.ContainsRune("◐◓◑◒◴◵◶◷◔◕⏳⌛✢✣✤✥✦✧✨✴✵✶✷✸✹✺✻✼✽✾✿", r)
}

func sanitizeTerminalTitle(title string) string {
	var b strings.Builder
	b.Grow(len(title))
	for _, r := range title {
		if isUnsupportedTitleRune(r) {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func isUnsupportedTitleRune(r rune) bool {
	if r == utf8.RuneError || r < 0x20 || r == 0x7f {
		return true
	}
	switch r {
	case '\ufe0e', '\ufe0f', '\u200b', '\u200c', '\u200d', '\ufeff', '\u20e3':
		return true
	case '✳', '✻', '✢', '✦', '✧', '✨':
		return true
	}
	if r >= 0x1f000 && r <= 0x1faff {
		return true
	}
	if (r >= 0xe000 && r <= 0xf8ff) || (r >= 0xf0000 && r <= 0xffffd) || (r >= 0x100000 && r <= 0x10fffd) {
		return true
	}
	return terminalHasEmoji(string(r))
}
