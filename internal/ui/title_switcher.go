package ui

import (
	"fmt"
	"image/color"
	"runtime"
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/connection"
)

func (a *App) toggleTitleSwitcher() {
	if a.titleSwitcherOpen {
		a.closeTitleSwitcher()
		return
	}
	a.titleSwitcherOpen = true
	a.titleSwitcherQuery = ""
	a.titleSwitcherFocus = true
}

func (a *App) closeTitleSwitcher() {
	a.titleSwitcherOpen = false
	a.titleSwitcherQuery = ""
	a.titleSwitcherFocus = false
}

func titleShortcutHint(n int) string {
	if runtime.GOOS == "darwin" {
		return fmt.Sprintf("⌘%d", n)
	}
	return fmt.Sprintf("Ctrl+%d", n)
}

func titleActionShortcutHint(letter string) string {
	if runtime.GOOS == "darwin" {
		return "⌘" + letter
	}
	return "Ctrl+" + letter
}

func (a *App) selectSessionByIndex(index int) bool {
	tabs := a.allSessions()
	if index < 0 || index >= len(tabs) {
		return false
	}
	target := tabs[index]
	if isSSHSession(target) {
		a.activateSSHTab(target)
	} else {
		a.selectSession(target)
	}
	return true
}

func (a *App) titleSwitcherButton(cx *el.Context) el.Element {
	colors := a.navigationColors()
	// Compact fixed icon-only session switcher (Rex-style workspace icon).
	bg := colSurface
	border := color.NRGBA{R: 0, G: 0, B: 0, A: 48}
	hoverBg := theme.RGB(0xF7F7FA)
	if activeDarkTheme {
		bg = theme.RGB(0x232934)
		border = color.NRGBA{R: 255, G: 255, B: 255, A: 30}
		hoverBg = theme.RGB(0x2B3240)
	}
	if a.titleSwitcherOpen {
		if activeDarkTheme {
			bg = theme.RGB(0x2D3443)
			border = color.NRGBA{R: 255, G: 255, B: 255, A: 54}
		} else {
			bg = colWhite
			border = color.NRGBA{R: 0, G: 0, B: 0, A: 72}
		}
	}
	pill := control().ID("title-session-switcher").Name("Session switcher").Selected(a.titleSwitcherOpen).
		W(el.Dp(32)).H(el.Dp(26)).NoShrink().Rounded(13).Center().
		Bg(bg).Border(1, border).Hover(func(style *el.Style) {
		if !a.titleSwitcherOpen {
			style.Bg(hoverBg)
		}
	}).CursorPointer().OnClick(a.toggleTitleSwitcher).Child(icon(cx, "workspace", 14, colors.ink))
	if a.titleSwitcherOpen {
		cx.Overlay("title-session-switcher-popover", el.Anchored("title-session-switcher", a.titleSessionSwitcherPopover(cx)).
			Placement(el.Bottom, el.Start).Offset(4).OnDismiss(a.closeTitleSwitcher))
	}
	return pill
}

func sanitizeNewSSHSessionName(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '/' || r == '.' {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-_")
}

func (a *App) titleSessionSwitcherPopover(cx *el.Context) el.Element {
	if a.titleSwitcherFocus {
		a.titleSwitcherFocus = false
		cx.Focus("title-switcher-filter")
	}
	query := strings.TrimSpace(a.titleSwitcherQuery)
	lowerQ := strings.ToLower(query)

	sessions := a.allSessions()
	type sessionEntry struct {
		idx   int
		sess  *sessionView
		label string
		icon  string
	}
	var matchedSessions []sessionEntry
	openHostIDs := map[string]bool{}
	for i, s := range sessions {
		if s.conn.ID != "" {
			openHostIDs[s.conn.ID] = true
		}
		label := s.conn.Title()
		sym := protoIcon(s.conn.Proto)
		if isSSHSession(s) {
			rawTitle, _ := s.terminalTabDetails()
			if agent := s.sessionAgentIcon(rawTitle); agent != "" {
				sym = agent
			}
			caption, _ := terminalTabActivity(rawTitle)
			short := shortSSHTabTitle(caption, s.conn.Title())
			if short != "" && short != s.conn.Title() {
				label = s.conn.Title() + " · " + short
			} else if s.conn.SSHKeepSession && s.conn.SSHSession != "" {
				label = s.conn.Title() + " · " + s.conn.SSHSession
			}
		}
		if lowerQ == "" || strings.Contains(strings.ToLower(label), lowerQ) || strings.Contains(strings.ToLower(s.conn.Host), lowerQ) {
			matchedSessions = append(matchedSessions, sessionEntry{idx: i, sess: s, label: label, icon: sym})
		}
	}

	var matchedHosts []connection.Profile
	if a.store != nil {
		for _, c := range a.store.List() {
			if lowerQ == "" && openHostIDs[c.ID] {
				continue
			}
			if lowerQ == "" || strings.Contains(strings.ToLower(c.Title()), lowerQ) || strings.Contains(strings.ToLower(c.Host), lowerQ) || strings.Contains(strings.ToLower(c.User), lowerQ) {
				matchedHosts = append(matchedHosts, c)
			}
		}
	}

	submitFilter := func() {
		if len(matchedSessions) > 0 {
			target := matchedSessions[0].sess
			a.closeTitleSwitcher()
			if isSSHSession(target) {
				a.activateSSHTab(target)
			} else {
				a.selectSession(target)
			}
			return
		}
		if len(matchedHosts) > 0 {
			host := matchedHosts[0]
			a.closeTitleSwitcher()
			a.openOrSelectSession(host)
			return
		}
		if query != "" && a.sess != nil && isSSHSession(a.sess) {
			host := a.sess.conn
			a.closeTitleSwitcher()
			if clean := sanitizeNewSSHSessionName(query); clean != "" {
				a.openChosenSSHTab(host, "resume", clean)
			} else {
				a.openChosenSSHTab(host, "new", "")
			}
		}
	}

	hairline := color.NRGBA{R: 0, G: 0, B: 0, A: 18}
	hoverRow := color.NRGBA{R: 0, G: 0, B: 0, A: 12}
	if activeDarkTheme {
		hairline = color.NRGBA{R: 255, G: 255, B: 255, A: 20}
		hoverRow = color.NRGBA{R: 255, G: 255, B: 255, A: 14}
	}

	// Flush borderless search header matching Rex's native macOS popover feel.
	transparent := color.NRGBA{}
	searchBox := el.Div().Row().Items(el.Center).Gap(6).H(el.Dp(32)).Px(10).Child(
		icon(cx, "search", 12, colMuted),
		el.Input().ID("title-switcher-filter").Name("Filter or create session").
			Placeholder("Filter or create...").Bind(&a.titleSwitcherQuery).
			TextSize(12).TextColor(colInk).Bg(transparent).Border(0, transparent).FocusStyle(noFocusOutline).
			Grow().OnSubmit(func(string) { submitFilter() }),
	)

	list := el.Div().ScrollY().MaxH(el.Dp(208)).P(5).Gap(1)
	for _, item := range matchedSessions {
		entry := item
		active := a.sess == entry.sess
		row := control().ID(fmt.Sprintf("title-switcher-session-%d", entry.idx)).Name("Switch to "+entry.label).
			Row().Items(el.Center).Gap(7).H(el.Dp(26)).Px(8).Rounded(6).CursorPointer().
			OnClick(func() {
				a.closeTitleSwitcher()
				if isSSHSession(entry.sess) {
					a.activateSSHTab(entry.sess)
				} else {
					a.selectSession(entry.sess)
				}
			})
		fg := colInk
		hintCol := colMuted
		if active {
			row.Bg(colAccent)
			fg = colWhite
			hintCol = color.NRGBA{R: 255, G: 255, B: 255, A: 205}
		} else {
			row.Hover(func(style *el.Style) { style.Bg(hoverRow) })
		}
		if active {
			row.Child(icon(cx, "check", 12, fg))
		} else {
			row.Child(el.Div().W(el.Dp(12)).H(el.Dp(12)).Center().Child(icon(cx, entry.icon, 11.5, programIconColor(entry.icon, colMuted, true, activeDarkTheme))))
		}
		row.Child(el.Text(entry.label).TextSize(12).Medium().TextColor(fg).MaxLines(1).Grow())
		if entry.idx < 9 {
			row.Child(el.Text(titleShortcutHint(entry.idx + 1)).TextSize(11).TextColor(hintCol).NoShrink())
		}
		list.Child(row)
	}

	if len(matchedHosts) > 0 && (lowerQ != "" || len(matchedSessions) <= 4) {
		if len(matchedSessions) > 0 {
			list.Child(el.Div().My(3).H(el.Dp(1)).Bg(hairline))
		}
		for _, host := range matchedHosts {
			h := host
			row := control().Name("Connect "+h.Title()).Row().Items(el.Center).Gap(7).H(el.Dp(26)).Px(8).Rounded(6).CursorPointer().
				Hover(func(style *el.Style) { style.Bg(hoverRow) }).
				OnClick(func() {
					a.closeTitleSwitcher()
					a.openOrSelectSession(h)
				}).Child(
				el.Div().W(el.Dp(12)).H(el.Dp(12)).Center().Child(icon(cx, protoIcon(h.Proto), 11.5, programIconColor(protoIcon(h.Proto), colMuted, true, activeDarkTheme))),
				el.Text(h.Title()).TextSize(12).TextColor(colInk).MaxLines(1).Grow(),
				el.Text(shortProtoLabel(h.Proto)).TextSize(10.5).TextColor(colMuted).NoShrink(),
			)
			list.Child(row)
		}
	}

	if len(matchedSessions) == 0 && len(matchedHosts) == 0 && query != "" && a.sess != nil && isSSHSession(a.sess) {
		createLabel := fmt.Sprintf("Create %q", query)
		list.Child(control().Name(createLabel).Row().Items(el.Center).Gap(7).H(el.Dp(26)).Px(8).Rounded(6).CursorPointer().
			Hover(func(style *el.Style) { style.Bg(hoverRow) }).OnClick(submitFilter).Child(
			icon(cx, "plus", 12, colAccent),
			el.Text(createLabel).TextSize(12).Medium().TextColor(colInk).MaxLines(1).Grow(),
		))
	}

	actions := el.Div().P(5).Gap(1).Child(
		control().ID("title-switcher-new-session").Name("New Session").Row().Items(el.Center).Gap(7).H(el.Dp(26)).Px(8).Rounded(6).CursorPointer().
			Hover(func(style *el.Style) { style.Bg(hoverRow) }).
			OnClick(func() {
				a.closeTitleSwitcher()
				if a.sess != nil && isSSHSession(a.sess) {
					a.openChosenSSHTab(a.sess.conn, "new", "")
					return
				}
				a.sshNewTabHost = nil
				a.sshNewTab = true
			}).Child(
			icon(cx, "workspace", 12, colInk),
			el.Text("New Session").TextSize(12).TextColor(colInk).Grow(),
			el.Text(titleActionShortcutHint("T")).TextSize(11).TextColor(colMuted).NoShrink(),
		),
		control().ID("title-switcher-add-host").Name("Add Remote Host").Row().Items(el.Center).Gap(7).H(el.Dp(26)).Px(8).Rounded(6).CursorPointer().
			Hover(func(style *el.Style) { style.Bg(hoverRow) }).
			OnClick(func() {
				a.closeTitleSwitcher()
				proto := ""
				if a.sess != nil && isSSHSession(a.sess) {
					proto = connection.ProtocolSSH
				}
				a.openEditor(connection.Profile{Proto: proto})
			}).Child(
			icon(cx, "globe", 12, colInk),
			el.Text("Add Remote Host…").TextSize(12).TextColor(colInk).Grow(),
		),
	)

	card := el.Div().Name("Session switcher menu").W(el.Dp(224)).Rounded(12).
		Bg(colSurface).TextColor(colInk).Border(1, hairline).Shadow(theme.ElevationMd).Child(
		searchBox,
		el.Div().H(el.Dp(1)).Bg(hairline),
		list,
		el.Div().H(el.Dp(1)).Bg(hairline),
		actions,
	)
	return card
}
