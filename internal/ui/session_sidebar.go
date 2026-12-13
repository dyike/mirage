package ui

import (
	"cmp"
	"runtime"
	"slices"
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

const sessionSidebarWidth float32 = 280

// Connection navigation belongs to the library, not to the remote screen. A
// future terminal view can use the same saved-profile list and selection state.
func (l *library) sessionSidebarToggle(cx *el.Context) el.Element {
	label := "Hide connections"
	if l.sidebarCollapsed() {
		label = "Show connections"
	}
	return l.a.sess.tool(cx, "session-connections-toggle", label, "sidebar", !l.sidebarCollapsed(), l.toggleSessionSidebar)
}

func (l *library) sidebarCollapsed() bool {
	if l.a.titleNavigation {
		if s := l.a.sess; s != nil {
			return s.sidebarCollapsed
		}
		return l.homeSidebarCollapsed
	}
	return l.a.store.Preferences().SidebarCollapsed
}

func (l *library) toggleSessionSidebar() {
	if l.a.titleNavigation {
		if s := l.a.sess; s != nil {
			s.sidebarCollapsed = !s.sidebarCollapsed
		} else {
			l.homeSidebarCollapsed = !l.homeSidebarCollapsed
		}
		l.sessionTarget = nil
		return
	}
	prefs := l.a.store.Preferences()
	prefs.SidebarCollapsed = !prefs.SidebarCollapsed
	if err := l.a.store.SetPreferences(prefs); err != nil {
		if l.a.sess != nil {
			l.a.sess.report("Couldn't save sidebar preference: " + err.Error())
		} else {
			l.a.status = "Couldn't save sidebar preference: " + err.Error()
		}
	}
	l.sessionTarget = nil
	if s := l.a.sess; s != nil && !s.connecting {
		s.screen.focusKeyboard()
	}
}

func (l *library) sessionSidebar(cx *el.Context) *el.DivEl {
	width, height := cx.ViewportSize()
	active := l.a.sess
	colors := l.a.navigationColors()
	tool := active.tool
	if l.a.unifiedNavigation() {
		tool = colors.toolButton
	}
	top := float32(44)
	if l.a.titleNavigation {
		top = 0
	} else if active.conn.Proto == connection.ProtocolSSH {
		top = 44
	}
	if active.terminalView == nil && active.desktopKeyRowVisible() && !active.connecting {
		top += 44
	}
	bottom := float32(0)
	if !l.a.desktop && active.terminalView != nil && !active.keyboardCollapsed {
		bottom = active.keyboardDockHeight(cx)
	}
	panel := el.Div().Name("Session connections sidebar").Absolute().Left(0).Top(top).
		W(el.Dp(min(sessionSidebarWidth, width))).H(el.Dp(max(0, height-top-bottom))).Bg(colors.sidebar).TextColor(colors.ink).P(12).Gap(12)
	heading := el.Div().Row().NoShrink().H(el.Dp(36)).Child(
		el.Text("Connections").TextSize(15).Bold().Grow(),
		tool(cx, "session-new-connection", "New Connection", "plus", false, func() { l.a.openEditor(connection.Profile{}) }),
	)
	if !l.a.unifiedNavigation() {
		heading.Child(tool(cx, "session-connection-settings", "Settings", "settings", false, l.a.openSettings))
	}
	panel.Child(heading)
	panel.Child(el.Input().ID("session-connection-search").Name("Search session connections").
		Placeholder("Search connections").Bind(&l.query).Bg(colors.field).TextColor(colors.ink).Border(0, colors.field).Rounded(8).P(10))
	list := el.Div().Name("Session saved connections").Grow().ScrollY().Gap(6)
	current := func(c connection.Profile) bool {
		return c.ID != "" && c.ID == active.conn.ID
	}
	row := func(c connection.Profile, selected bool) el.Element {
		bg := colors.field
		if selected {
			bg = colors.selected
		}
		protocol := protoLabel[c.Proto]
		if protocol == "" {
			protocol = strings.ToUpper(c.Proto)
		}
		status := protocol
		if selected {
			status += " · Connected"
			if active.connecting {
				status = protocol + " · Connecting"
			}
			if active.sshEnded != "" {
				status = protocol + " · Ended"
			}
		}
		return control().Name("Session connection: "+c.Title()).Selected(selected).NoShrink().Rounded(8).Bg(bg).P(10).Gap(3).
			CursorPointer().OnClick(func() {
			if selected {
				l.sessionTarget = nil
				active.screen.focusKeyboard()
			} else if l.a.unifiedNavigation() {
				l.a.openOrSelectSession(c)
			} else {
				l.sessionTarget = &c
			}
		}).Child(el.Text(c.Title()).TextSize(13).Medium().MaxLines(1),
			el.Text(c.Host).TextSize(11).TextColor(colors.muted).MaxLines(1),
			el.Text(status).TextSize(11).TextColor(colors.muted).MaxLines(1))
	}
	list.Child(el.Text("Current connection").TextSize(11).TextColor(colors.muted), row(active.conn, true))
	profiles := l.a.store.List()
	slices.SortStableFunc(profiles, func(a, b connection.Profile) int {
		if n := cmp.Compare(a.Group, b.Group); n != 0 {
			return n
		}
		return cmp.Compare(a.Title(), b.Title())
	})
	query := strings.ToLower(strings.TrimSpace(l.query))
	group, count := "", 0
	for _, c := range profiles {
		if current(c) || query != "" && !strings.Contains(strings.ToLower(c.Title()+" "+c.Host+" "+c.Group+" "+c.Proto), query) {
			continue
		}
		if count == 0 || c.Group != group {
			group = c.Group
			label := group
			if label == "" {
				label = "Saved connections"
			}
			list.Child(el.Text(label).TextSize(11).TextColor(colors.muted).Pt(10))
		}
		list.Child(row(c, false))
		count++
	}
	if count == 0 {
		list.Child(el.Text("No other matching connections").TextSize(12).TextColor(colors.muted).Py(12))
	}
	panel.Child(list)
	if l.a.unifiedNavigation() {
		return panel.Child(
			el.Div().H(el.Dp(1)).NoShrink().Bg(colors.divider),
			l.sidebarSettings(cx, "session-connection-settings"),
		)
	}
	if target := l.sessionTarget; target != nil && active.conn.Proto == connection.ProtocolSSH && target.Proto == connection.ProtocolSSH {
		panel.Child(active.desktopAction(cx, "session-open-ssh-tab", "Open in new SSH tab", "", false, func() { l.sessionTarget = nil; l.a.connect(*target) }))
		return panel
	}
	if target := l.sessionTarget; target != nil {
		panel.Child(el.Div().Name("Switch connection confirmation").MaxH(el.Dp(min(240, max(80, height-top-160)))).ScrollY().P(10).Rounded(8).Bg(colors.field).Gap(8).Child(
			el.Text("Connect to "+target.Title()+"?").TextSize(13).Medium(),
			el.Text("The current connection stays open in the background.").TextSize(12).TextColor(colors.muted),
			active.desktopAction(cx, "session-switch-confirm", "Switch connection", "", false, func() {
				l.sessionTarget = nil
				l.a.openOrSelectSession(*target)
			}),
			active.desktopAction(cx, "session-switch-cancel", "Keep current connection", "", false, func() { l.sessionTarget = nil }),
		))
	}
	return panel
}

func (l *library) sidebarSettings(cx *el.Context, id string) el.Element {
	colors := l.a.navigationColors()
	shortcut := "Ctrl+,"
	if runtime.GOOS == "darwin" {
		shortcut = "⌘,"
	}
	return control().ID(id).Name("Settings").NoShrink().H(el.Dp(34)).Px(8).
		Row().Items(el.Center).Gap(8).Rounded(6).CursorPointer().
		Hover(func(style *el.Style) { style.Bg(colors.selected) }).OnClick(l.a.openSettings).
		Child(icon(cx, "settings", 16, colors.ink), el.Text("Settings").TextSize(13).TextColor(colors.ink).Grow(),
			el.Text(shortcut).TextSize(12).TextColor(colors.muted))
}
