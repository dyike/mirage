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
	sshclient "github.com/dyike/mirage/internal/ssh"
)

type sshSessionBrowser struct {
	items      []sshclient.SessionInfo
	loading    bool
	err        string
	generation uint64
	pendingEnd string
	ending     bool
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

func (a *App) sshSessionCards(cx *el.Context, c connection.Profile, names []string) el.Element {
	titleRow := el.Div().Row().Items(el.Center).Gap(6).Grow().Child(
		el.Text("Sessions").TextSize(13).Medium().TextColor(colMuted),
	)
	if len(names) > 0 {
		titleRow.Child(el.Div().Px(7).Py(2).Rounded(10).Bg(colField).Child(
			el.Text(fmt.Sprint(len(names))).TextSize(11).Medium().TextColor(colMuted),
		))
	}
	refreshIcon := icon(cx, "refresh", 13, colAccent)
	if a.sshSessionBrowser.loading {
		refreshIcon = kit.Spinner().Size(12).Label("").Color(colAccent).Render(cx)
	}
	header := el.Div().Row().Items(el.Center).Px(2).Child(
		titleRow,
		control().Name("Refresh SSH sessions").Row().Items(el.Center).Gap(5).Px(8).Py(4).Rounded(8).
			OnClick(a.loadSSHSessionDetails).Child(
			refreshIcon,
			el.Text("Refresh").TextSize(12).Medium().TextColor(colAccent),
		),
	)
	section := el.Div().Gap(10).Child(header)
	if a.sshSessionBrowser.err != "" {
		section.Child(el.Div().Row().Items(el.Center).Gap(8).Px(12).Py(9).Rounded(10).Bg(colStatusBg).Child(
			el.Div().NoShrink().Child(icon(cx, "info", 14, colStatusInk)),
			el.Text(a.sshSessionBrowser.err).TextSize(12).TextColor(colStatusInk).Grow(),
		))
	}
	cards := make([]sshSessionCardData, 0, len(names))
	for _, name := range names {
		info := sshclient.SessionInfo{Name: name}
		known := false
		for _, v := range a.sshSessionBrowser.items {
			if v.Name == name {
				info = v
				known = true
				break
			}
		}
		subject, status, priority := name, "Saved", 3
		if strings.HasPrefix(name, "mirage-") {
			subject = "Saved terminal"
		}
		if known {
			subject = sshSessionSubject(info)
			status = "Detached"
			priority = 2
			if info.Attached {
				status = "Attached"
				priority = 1
			}
		}
		openHere := false
		for _, s := range a.sshTabList() {
			if s.conn.Host == c.Host && s.conn.User == c.User && s.conn.Tunnel == c.Tunnel && s.conn.SSHKeepSession && s.conn.SSHSession == name && s.sshEnded == "" {
				status = "Open in Mirage"
				openHere = true
				priority = 0
				break
			}
		}
		cards = append(cards, sshSessionCardData{
			name:     name,
			info:     info,
			known:    known,
			subject:  subject,
			status:   status,
			openHere: openHere,
			priority: priority,
		})
	}
	sort.SliceStable(cards, func(i, j int) bool {
		return cards[i].priority < cards[j].priority
	})

	endBg, endInk := sshSessionEndStyle()

	for _, item := range cards {
		name := item.name
		dotCol, badgeBg, badgeInk := sshSessionBadgeStyle(item.status)
		badge := el.Div().Px(8).Py(3).Rounded(6).Bg(badgeBg).NoShrink().Child(
			el.Text(item.status).TextSize(10).Medium().TextColor(badgeInk),
		)
		resumeBody := control().Name("Resume: "+name).Px(14).Pt(12).Pb(10).Gap(6).
			OnClick(func() { a.openChosenSSHTab(c, "resume", name) }).Child(
			el.Div().Row().Gap(8).Items(el.Center).Child(
				el.Div().Size(el.Dp(8)).NoShrink().Rounded(4).Bg(dotCol),
				el.Text(item.subject).TextSize(15).Medium().MaxLines(1).Grow(),
				badge,
			),
		)
		if item.info.Directory != "" {
			resumeBody.Child(el.Div().Row().Items(el.Center).Gap(6).Pl(16).Child(
				el.Div().NoShrink().Child(icon(cx, "folder", 12, colMuted)),
				el.Text(item.info.Directory).TextSize(12).TextColor(colMuted).MaxLines(1).Grow(),
			))
		}

		meta := name
		if item.info.Command != "" {
			meta = item.info.Command + " · " + name
		}
		actionLabel := "Resume"
		if item.openHere {
			actionLabel = "Switch"
		}
		footerActions := el.Div().Row().Items(el.Center).Gap(8).NoShrink()
		if item.known {
			footerActions.Child(
				control().Name("End remote session: "+name).Row().Items(el.Center).Gap(4).Px(8).Py(5).Rounded(7).Bg(endBg).
					OnClick(func() { a.sshSessionBrowser.pendingEnd = name }).Child(
					icon(cx, "trash", 12, endInk),
					el.Text("End").TextSize(11).Medium().TextColor(endInk),
				),
			)
		}
		footerActions.Child(
			control().Row().Items(el.Center).Gap(2).Px(8).Py(5).Rounded(7).
				OnClick(func() { a.openChosenSSHTab(c, "resume", name) }).Child(
				el.Text(actionLabel).TextSize(12).Medium().TextColor(colAccent),
				icon(cx, "hide-toolbar-right", 13, colAccent),
			),
		)
		cardFooter := el.Div().Row().Items(el.Center).Gap(8).Px(14).Py(8).Child(
			el.Text(meta).TextSize(11).Mono().TextColor(colMuted).MaxLines(1).Grow(),
			footerActions,
		)

		card := el.Div().NoShrink().Rounded(14).Bg(colSurface).Border(1, colLine).Child(
			resumeBody,
			el.Div().H(el.Dp(1)).Mx(14).Bg(colDivider),
			cardFooter,
		)
		section.Child(card)
	}
	if len(names) == 0 {
		section.Child(el.Div().P(20).Rounded(14).Bg(colSurface).Border(1, colLine).Center().Gap(6).Child(
			icon(cx, "terminal", 24, colMuted),
			el.Text("No persistent sessions").TextSize(14).Medium(),
			el.Text("Start a persistent terminal above to return to your work later.").TextSize(12).TextColor(colMuted),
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
	destructiveRed := theme.RGB(0xFF3B30)

	confirmBtn := prominentGlass(control().Name("Confirm end remote session").Row().Items(el.Center).Gap(6).Px(16).Py(10).Rounded(18).TextColor(colWhite), destructiveRed).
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
			regularGlass(control().Name("Cancel end remote session").Px(16).Py(10).Rounded(18)).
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
