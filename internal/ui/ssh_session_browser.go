package ui

import (
	"context"
	"fmt"
	"image/color"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/connection"
	sshclient "github.com/dyike/mirage/pkg/protocol/ssh"
)

type sshSessionBrowser struct {
	items      []sshclient.SessionInfo
	loading    bool
	err        string
	generation uint64
	pendingEnd string
	ending     bool
	dismissing bool
}

func (a *App) loadSSHSessionDetails() {
	generation := a.sshSessionBrowser.generation + 1
	a.sshSessionBrowser = sshSessionBrowser{generation: generation}
	if a.sshNewTabHost == nil {
		return
	}
	host := a.sshNewTabHost
	for _, s := range a.sshTabList() {
		if s.conn.Host != host.Host || s.conn.User != host.User || s.conn.Tunnel != host.Tunnel || s.terminal == nil || s.sshEnded != "" {
			continue
		}
		a.sshSessionBrowser.loading = true
		terminal := s.terminal
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			items, err := terminal.PersistentSessions(ctx)
			core.Update(func() {
				if a.sshNewTabHost != host || a.sshSessionBrowser.generation != generation {
					return
				}
				a.sshSessionBrowser.loading = false
				a.sshSessionBrowser.items = items
				if err != nil {
					a.sshSessionBrowser.err = "Remote details unavailable. Showing saved sessions."
				}
			})
		}()
		return
	}
	a.sshSessionBrowser.err = "Connect to this host to load live session details."
}

func sshSessionSubject(info sshclient.SessionInfo) string {
	title, _ := terminalTabActivity(info.Title)
	shell := info.Command == "sh" || info.Command == "bash" || info.Command == "zsh" || info.Command == "fish"
	if !shell && title != "" && title != info.Name && title != info.Command {
		return title
	}
	cmd := info.Command
	if cmd == "" {
		cmd = "Terminal"
	}
	if dir := path.Base(info.Directory); dir != "" && dir != "." && dir != "/" {
		return cmd + " · " + dir
	}
	return cmd
}

type sshSessionCardData struct {
	name     string
	info     sshclient.SessionInfo
	known    bool
	subject  string
	status   string
	openHere bool
	priority int
}

func sshSessionBadgeStyle(status string) (dot, bg, ink color.NRGBA) {
	switch status {
	case "Open in Mirage":
		if activeDarkTheme {
			return colOnline, theme.RGB(0x163122), theme.RGB(0x6EE096)
		}
		return colOnline, theme.RGB(0xE6F6EC), theme.RGB(0x1B7339)
	case "Attached":
		if activeDarkTheme {
			return colAccent, theme.RGB(0x162A42), theme.RGB(0x74B9FF)
		}
		return colAccent, theme.RGB(0xE6F1FF), theme.RGB(0x005EC4)
	case "Detached":
		return colOffline, colField, colMuted
	default:
		return colLine, colField, colMuted
	}
}

func sshSessionEndStyle() (bg, ink color.NRGBA) {
	if activeDarkTheme {
		return theme.RGB(0x361E1E), theme.RGB(0xFF7B72)
	}
	return theme.RGB(0xFDECEB), theme.RGB(0xC62828)
}

// sshSessionSubtitle returns a meaningful path subtitle for a session row.
// When the shell title carries "user@host:<dir>" (the live cwd), prefer that
// over the session's initial spawn directory; omit bare home ("~") so rows
// don't display stale or meaningless "~" lines.
func sshSessionSubtitle(rawTitle, dir string) string {
	title := strings.TrimSpace(rawTitle)
	if at := strings.IndexByte(title, '@'); at > 0 {
		if colon := strings.IndexByte(title[at:], ':'); colon > 0 {
			if liveDir := strings.TrimSpace(title[at+colon+1:]); liveDir != "" {
				dir = liveDir
			}
		}
	}
	short := sshSessionShortPath(dir)
	if short == "" || short == "~" || short == "/" {
		return ""
	}
	return short
}

func sshSessionShortPath(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	if strings.HasPrefix(dir, "/Users/") {
		if rest := dir[len("/Users/"):]; strings.Contains(rest, "/") {
			dir = "~" + rest[strings.IndexByte(rest, '/'):]
		} else {
			dir = "~"
		}
	} else if strings.HasPrefix(dir, "/home/") {
		if rest := dir[len("/home/"):]; strings.Contains(rest, "/") {
			dir = "~" + rest[strings.IndexByte(rest, '/'):]
		} else {
			dir = "~"
		}
	}
	return dir
}

func (a *App) sshSessionCards(cx *el.Context, c connection.Profile, names []string) el.Element {
	refreshIcon := icon(cx, "refresh", 13, colAccent)
	if a.sshSessionBrowser.loading {
		refreshIcon = kit.Spinner().Size(12).Label("").Color(colAccent).Render(cx)
	}
	refreshBtn := control().Name("Refresh SSH sessions").Row().Items(el.Center).Gap(5).Px(8).Py(4).Rounded(8).
		CursorPointer().OnClick(a.loadSSHSessionDetails).Child(
		refreshIcon,
		el.Text("Refresh").TextSize(12).Medium().TextColor(colAccent),
	)

	section := el.Div().Gap(16)
	if a.sshSessionBrowser.err != "" {
		section.Child(el.Div().Row().Items(el.Center).Gap(8).Px(12).Py(9).Rounded(12).Bg(colStatusBg).Child(
			el.Div().NoShrink().Child(icon(cx, "info", 14, colStatusInk)),
			el.Text(a.sshSessionBrowser.err).TextSize(12).TextColor(colStatusInk).Grow(),
		))
	}

	// Collect all tabs currently open in Mirage for this host (both persistent and temporary).
	var openTabs []*sessionView
	openPersistent := map[string]*sessionView{}
	for _, s := range a.sshTabList() {
		if s.conn.Host == c.Host && s.conn.User == c.User && s.conn.Tunnel == c.Tunnel && s.sshEnded == "" {
			openTabs = append(openTabs, s)
			if s.conn.SSHKeepSession && s.conn.SSHSession != "" {
				openPersistent[s.conn.SSHSession] = s
			}
		}
	}

	// Collect background (detached / saved) persistent sessions not currently open in Mirage.
	var background []sshSessionCardData
	for _, name := range names {
		if _, isOpen := openPersistent[name]; isOpen {
			continue
		}
		info := sshclient.SessionInfo{Name: name}
		known := false
		for _, v := range a.sshSessionBrowser.items {
			if v.Name == name {
				info = v
				known = true
				break
			}
		}
		subject, status, priority := name, "Saved", 2
		if strings.HasPrefix(name, "mirage-") {
			subject = "Saved terminal"
		}
		if known {
			subject = sshSessionSubject(info)
			status = "Detached"
			priority = 1
			if info.Attached {
				status = "Attached"
				priority = 0
			}
		}
		background = append(background, sshSessionCardData{
			name:     name,
			info:     info,
			known:    known,
			subject:  shortSSHTabTitle(subject, "Terminal"),
			status:   status,
			priority: priority,
		})
	}
	sort.SliceStable(background, func(i, j int) bool {
		return background[i].priority < background[j].priority
	})

	endBg, endInk := sshSessionEndStyle()
	_, currentBg, currentInk := sshSessionBadgeStyle("Open in Mirage")
	refreshPlaced := false

	sectionHeader := func(title string, count int, withRefresh bool) el.Element {
		left := el.Div().Row().Items(el.Center).Gap(6).Grow().Child(
			el.Text(title).TextSize(13).Medium().TextColor(colMuted),
		)
		if count > 0 {
			left.Child(el.Div().Px(7).Py(2).Rounded(10).Bg(colField).Child(
				el.Text(fmt.Sprint(count)).TextSize(11).Medium().TextColor(colMuted),
			))
		}
		row := el.Div().Row().Items(el.Center).Px(4).Child(left)
		if withRefresh {
			refreshPlaced = true
			row.Child(refreshBtn)
		}
		return row
	}

	// 1. Open tabs (both Persistent and Temporary, unified in one native grouped card).
	if len(openTabs) > 0 {
		card := el.Div().Rounded(16).Bg(colSurface)
		if activeDarkTheme {
			card.Border(1, colDivider)
		}
		for i, tab := range openTabs {
			t := tab
			isCurrent := t == a.sess
			rawTitle, dir := t.terminalTabDetails()
			caption, _ := terminalTabActivity(rawTitle)
			title := shortSSHTabTitle(caption, t.conn.Title())
			sub := sshSessionSubtitle(caption, dir)

			dotCol := colAccent
			if isCurrent {
				dotCol = colOnline
			} else if !t.conn.SSHKeepSession {
				dotCol = colMuted
			}

			rowName := "Switch to SSH tab: " + title
			if t.conn.SSHKeepSession && t.conn.SSHSession != "" {
				rowName = "Resume: " + t.conn.SSHSession
			}
			titleLine := el.Div().Row().Items(el.Center).Gap(7).Child(
				el.Div().Size(el.Dp(7)).NoShrink().Rounded(3.5).Bg(dotCol),
				el.Text(title).TextSize(15).Medium().MaxLines(1).Grow(),
			)

			body := control().Name(rowName).Grow().W(el.Dp(0)).Pl(14).Pr(8).Py(12).Gap(3).CursorPointer().
				OnClick(func() {
					a.sshNewTab, a.sshNewTabHost = false, nil
					a.activateSSHTab(t)
				}).Child(titleLine)
			if sub != "" {
				body.Child(el.Div().Pl(14).Child(
					el.Text(sub).TextSize(12).TextColor(colMuted).MaxLines(1),
				))
			}

			row := el.Div().Row().Items(el.Center).Child(body)
			if !t.conn.SSHKeepSession {
				row.Child(el.Div().H(el.Dp(22)).Px(8).Mr(8).Rounded(7).Bg(colField).NoShrink().Center().Child(
					el.Text("Temp").TextSize(11).Medium().TextColor(colMuted),
				))
			} else if isCurrent {
				row.Child(el.Div().H(el.Dp(22)).Px(8).Mr(8).Rounded(7).Bg(currentBg).NoShrink().Center().Child(
					el.Text("Current").TextSize(11).Medium().TextColor(currentInk),
				))
			}
			if !t.conn.SSHKeepSession {
				row.Child(control().Name("Close temporary SSH tab: "+title).Size(el.Dp(32)).Mr(10).NoShrink().Rounded(10).Bg(colField).
					Center().CursorPointer().OnClick(func() { a.closeSSHTab(t) }).
					Child(icon(cx, "close", 14, colMuted)))
			} else if t.conn.SSHSession != "" {
				sessName := t.conn.SSHSession
				knownRemote := false
				for _, v := range a.sshSessionBrowser.items {
					if v.Name == sessName {
						knownRemote = true
						break
					}
				}
				if knownRemote {
					row.Child(control().Name("End remote session: "+sessName).Size(el.Dp(32)).Mr(10).NoShrink().Rounded(10).Bg(endBg).
						Center().CursorPointer().OnClick(func() { a.sshSessionBrowser.pendingEnd = sessName }).
						Child(icon(cx, "trash", 14, endInk)))
				}
			}
			if i > 0 {
				card.Child(el.Div().H(el.Dp(1)).Ml(28).Bg(colDivider))
			}
			card.Child(row)
		}
		section.Child(el.Div().Gap(8).Child(
			sectionHeader("Open", len(openTabs), true),
			card,
		))
	}

	// 2. Background (detached / saved persistent sessions on this host).
	if len(background) > 0 {
		card := el.Div().Rounded(16).Bg(colSurface)
		if activeDarkTheme {
			card.Border(1, colDivider)
		}
		for i, item := range background {
			name := item.name
			dotCol, _, _ := sshSessionBadgeStyle(item.status)
			sub := sshSessionSubtitle(item.info.Title, item.info.Directory)

			titleLine := el.Div().Row().Items(el.Center).Gap(7).Child(
				el.Div().Size(el.Dp(7)).NoShrink().Rounded(3.5).Bg(dotCol),
				el.Text(item.subject).TextSize(15).Medium().MaxLines(1).Grow(),
			)

			body := control().Name("Resume: "+name).Grow().W(el.Dp(0)).Pl(14).Pr(8).Py(12).Gap(3).CursorPointer().
				OnClick(func() { a.openChosenSSHTab(c, "resume", name) }).Child(titleLine)
			if sub != "" {
				body.Child(el.Div().Pl(14).Child(
					el.Text(sub).TextSize(12).TextColor(colMuted).MaxLines(1),
				))
			}

			row := el.Div().Row().Items(el.Center).Child(body)
			if item.status == "Attached" {
				_, badgeBg, badgeInk := sshSessionBadgeStyle(item.status)
				row.Child(el.Div().H(el.Dp(22)).Px(8).Mr(8).Rounded(7).Bg(badgeBg).NoShrink().Center().Child(
					el.Text("Elsewhere").TextSize(11).Medium().TextColor(badgeInk),
				))
			}
			if item.known {
				row.Child(control().Name("End remote session: "+name).Size(el.Dp(32)).NoShrink().Rounded(10).Bg(endBg).
					Center().CursorPointer().OnClick(func() { a.sshSessionBrowser.pendingEnd = name }).
					Child(icon(cx, "trash", 14, endInk)))
			}
			row.Child(el.Div().Pl(4).Pr(10).NoShrink().Child(icon(cx, "hide-toolbar-right", 14, colMuted)))
			if i > 0 {
				card.Child(el.Div().H(el.Dp(1)).Ml(28).Bg(colDivider))
			}
			card.Child(row)
		}
		section.Child(el.Div().Gap(8).Child(
			sectionHeader("Background", len(background), !refreshPlaced),
			card,
		))
	}

	if len(openTabs) == 0 && len(background) == 0 {
		section.Child(el.Div().Gap(8).Child(
			sectionHeader("Sessions", 0, !refreshPlaced),
			el.Div().P(20).Rounded(16).Bg(colSurface).Center().Gap(6).Child(
				icon(cx, "terminal", 22, colMuted),
				el.Text("No active sessions").TextSize(14).Medium(),
				el.Text("Start a session above to connect to this host.").TextSize(12).TextColor(colMuted),
			),
		))
	}
	return section
}

func (a *App) endRemoteSSHSessionDialog(cx *el.Context) el.Element {
	c := *a.sshNewTabHost
	name := a.sshSessionBrowser.pendingEnd
	w, _ := cx.ViewportSize()
	subject := name
	for _, item := range a.sshSessionBrowser.items {
		if item.Name == name {
			subject = sshSessionSubject(item)
			break
		}
	}
	endBg, endInk := sshSessionEndStyle()

	confirmBtn := destructiveButton(control().Name("Confirm end remote session").Row().Items(el.Center).Gap(6).Px(16).Py(10).Rounded(12)).
		OnClick(func() { a.endRemoteSSHSession(c, name) })
	if a.sshSessionBrowser.ending {
		confirmBtn.Child(kit.Spinner().Size(12).Label("").Color(colWhite).Render(cx))
	}
	confirmBtn.Child(el.Text("End session").TextSize(13).Medium())

	return el.Div().Name("End remote session confirmation").W(el.Dp(min(380, w-40))).P(20).Gap(14).Rounded(20).Bg(colSurface).Border(1, colLine).TextColor(colInk).Child(
		el.Div().Row().Items(el.Center).Gap(10).Child(
			el.Div().Size(el.Dp(32)).NoShrink().Rounded(10).Bg(endBg).Center().Child(icon(cx, "trash", 16, endInk)),
			el.Text("End remote session?").TextSize(17).Bold().Grow(),
		),
		el.Div().Px(12).Py(9).Rounded(10).Bg(colEditor).Gap(2).Child(
			el.Text(subject).TextSize(14).Medium().MaxLines(1),
			el.Text(name).TextSize(11).Mono().TextColor(colMuted).MaxLines(1),
		),
		el.Text("This stops the shell and any programs running in it. Close the tab instead to keep them running.").TextSize(13).TextColor(colMuted),
		el.Div().Row().Justify(el.End).Gap(10).Disabled(a.sshSessionBrowser.ending).Child(
			secondaryButton(control().Name("Cancel end remote session").Px(16).Py(10).Rounded(12)).
				OnClick(func() { a.sshSessionBrowser.pendingEnd = "" }).Child(el.Text("Cancel").TextSize(13).Medium()),
			confirmBtn,
		),
	)
}

func (s *sessionView) terminalTabDetails() (string, string) {
	title, dir := s.sshTitle, s.sshDirectory
	if s.terminal != nil {
		liveTitle, liveDir := s.terminal.Details()
		if title == "" {
			title = liveTitle
		}
		if dir == "" {
			dir = liveDir
		}
	}
	if parsed, err := url.Parse(dir); err == nil && parsed.Scheme == "file" {
		dir = parsed.Path
	}
	if title == "" {
		title = s.conn.Title()
	}
	return strings.Join(strings.Fields(title), " "), dir
}
func (s *sessionView) refreshSSHMetadata() {
	if s.sshMetadataBusy || s.terminal == nil || s.sshEnded != "" || s.screen.renderSuspended.Load() {
		return
	}
	s.sshMetadataBusy = true
	s.sshMetadataAt = time.Now()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		items, err := s.terminal.PersistentSessions(ctx)
		core.Update(func() {
			s.sshMetadataBusy = false
			if err != nil || !s.a.hasSSHTab(s) {
				return
			}
			for _, info := range items {
				if info.Name == s.conn.SSHSession {
					s.sshTitle = sshSessionSubject(info)
					s.sshDirectory = info.Directory
					break
				}
			}
		})
	}()
}

func compactTerminalDirectory(dir string) string {
	parts := strings.Split(strings.TrimRight(dir, "/"), "/")
	if len(parts) > 3 {
		return "…/" + strings.Join(parts[len(parts)-2:], "/")
	}
	return dir
}

func (a *App) endRemoteSSHSession(c connection.Profile, name string) {
	if a.sshSessionBrowser.ending {
		return
	}
	for _, tab := range a.sshTabList() {
		if tab.conn.Host != c.Host || tab.conn.User != c.User || tab.conn.Tunnel != c.Tunnel || tab.terminal == nil || tab.sshEnded != "" {
			continue
		}
		a.sshSessionBrowser.ending = true
		terminal := tab.terminal
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			err := terminal.EndPersistentSession(ctx, name)
			core.Update(func() {
				a.sshSessionBrowser.ending = false
				if err != nil {
					a.sshSessionBrowser.err = err.Error()
					return
				}
				a.sshSessionBrowser.pendingEnd = ""
				for _, s := range a.sshTabList() {
					if s.conn.Host == c.Host && s.conn.User == c.User && s.conn.Tunnel == c.Tunnel && s.conn.SSHSession == name && s.conn.SSHKeepSession {
						s.sshEnded = "Remote session ended."
					}
				}
				if saved, ok := a.store.Get(c.ID); ok && saved.Host == c.Host && saved.User == c.User && saved.SSHSession == name {
					saved.SSHSession = ""
					_, _ = a.store.Put(saved)
				}
				if host := a.sshNewTabHost; host != nil && host.Host == c.Host && host.User == c.User && host.Tunnel == c.Tunnel && host.SSHSession == name {
					host.SSHSession = ""
				}
				a.loadSSHSessionDetails()
			})
		}()
		return
	}
	a.sshSessionBrowser.err = "Connect to this host before ending a remote session."
}
