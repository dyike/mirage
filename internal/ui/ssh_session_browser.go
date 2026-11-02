package ui

import (
	"context"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	sshclient "github.com/dyike/mirage/internal/ssh"
)

type sshSessionBrowser struct {
	items      []sshclient.SessionInfo
	loading    bool
	err        string
	generation uint64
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
	title := strings.TrimSpace(info.Title)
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

func (a *App) sshSessionCards(cx *el.Context, c connection.Profile, names []string) el.Element {
	header := el.Div().Row().Items(el.Center).Child(el.Text("Your sessions").TextSize(14).Medium().Grow(),
		control().Name("Refresh SSH sessions").P(8).OnClick(a.loadSSHSessionDetails).Child(el.Text("Refresh").TextSize(12).TextColor(colAccent)))
	section := el.Div().Gap(8).Child(header)
	if a.sshSessionBrowser.loading {
		section.Child(el.Text("Reading session details…").TextSize(12).TextColor(colMuted))
	}
	if a.sshSessionBrowser.err != "" {
		section.Child(el.Text(a.sshSessionBrowser.err).TextSize(12).TextColor(colMuted))
	}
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
		subject, status := name, "Saved · not verified"
		if strings.HasPrefix(name, "mirage-") {
			subject = "Saved terminal"
		}
		if known {
			subject = sshSessionSubject(info)
			status = "Detached"
			if info.Attached {
				status = "Attached"
			}
		}
		for _, s := range a.sshTabList() {
			if s.conn.Host == c.Host && s.conn.User == c.User && s.conn.Tunnel == c.Tunnel && s.conn.SSHKeepSession && s.conn.SSHSession == name && s.sshEnded == "" {
				status = "Open in Mirage"
				break
			}
		}
		badge := el.Div().Px(7).Py(3).Rounded(5).Bg(colSurface).Child(el.Text(status).TextSize(10).TextColor(colMuted))
		card := control().Name("Resume: "+name).NoShrink().P(14).Gap(8).Rounded(12).Bg(colGround).Border(1, colLine).OnClick(func() { a.openChosenSSHTab(c, "resume", name) }).Child(
			el.Div().Row().Gap(8).Items(el.Center).Child(el.Text(subject).TextSize(15).Medium().MaxLines(2).Grow(), badge),
		)
		if info.Directory != "" {
			card.Child(el.Text(info.Directory).TextSize(12).TextColor(colMuted).MaxLines(1))
		}
		meta := name
		if info.Command != "" {
			meta = info.Command + "  ·  " + name
		}
		card.Child(el.Div().Row().Items(el.Center).Gap(8).Child(el.Text(meta).TextSize(10).TextColor(colMuted).MaxLines(1).Grow(), el.Text("Resume ›").TextSize(12).TextColor(colAccent)))
		section.Child(card)
	}
	if len(names) == 0 {
		section.Child(el.Div().P(16).Rounded(12).Bg(colGround).Gap(6).Child(el.Text("No sessions yet").TextSize(14).Medium(), el.Text("Create a persistent terminal to return to your work later.").TextSize(12).TextColor(colMuted)))
	}
	return section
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
