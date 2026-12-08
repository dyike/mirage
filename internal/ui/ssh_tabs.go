package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/mirage/internal/connection"
)

const sshTabHeight = 40
const sshTabWidth = 134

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
func (a *App) sshTabBar(cx *el.Context) el.Element {
	if s := a.sess; s != nil && s.terminal != nil && s.conn.SSHKeepSession {
		if s.sshMetadataAt.IsZero() {
			s.refreshSSHMetadata()
		}
		cx.Poll(&s.sshMetadataAt, 10*time.Second, func() bool { s.refreshSSHMetadata(); return false })
	}
	if a.sshRevealTab {
		cx.ScrollToX("ssh-tab-scroll", float32(max(0, slices.Index(a.sshTabList(), a.sess)))*(sshTabWidth+4))
		a.sshRevealTab = false
	}
	row := el.Div().Row().Items(el.Center).Gap(4).NoShrink()
	for i, s := range a.sshTabList() {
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
		tab := el.Div().Row().NoShrink().Rounded(6).Bg(colChromeKey)
		if a.sess == s {
			tab.Bg(colChromeHi)
		}
		id := fmt.Sprint("ssh-tab-", s.sshTabID)
		title, directory := s.terminalTabDetails()
		caption, busy := terminalTabActivity(title)
		if caption == "" {
			caption = s.conn.Title()
		}
		heading := el.Div().Row().Items(el.Center).Gap(4)
		if busy {
			heading.Child(kit.Spinner().Size(12).Label("").Color(colOnChrome).Render(cx))
		}
		heading.Child(el.Text(caption).TextSize(12).Medium().MaxLines(1))
		face := el.Div().Child(heading)
		if directory != "" {
			face.Child(el.Text(compactTerminalDirectory(directory)).TextSize(10).TextColor(colChromeDim).MaxLines(1))
		}
		tab.Child(control().ID(id).Name("SSH tab: "+label).Selected(a.sess == s).W(el.Dp(110)).H(el.Dp(34)).Px(8).Center().OnClick(func() { a.activateSSHTab(s) }).Child(face),
			control().ID(id+"-close").Name("Close SSH tab: "+label).W(el.Dp(24)).H(el.Dp(34)).Center().OnClick(func() { a.closeSSHTab(s) }).Child(icon(cx, "close", 14, colOnChrome)))
		row.Child(tab)
	}
	row.Child(control().ID("ssh-new-tab").Name("New SSH tab").Size(el.Dp(26)).NoShrink().Center().Rounded(6).Bg(colChromeKey).OnClick(func() { a.sshNewTabHost = nil; a.sshNewTab = true }).Child(icon(cx, "plus", 16, colOnChrome)))
	return el.Div().Name("SSH tabs").Row().NoShrink().H(el.Dp(sshTabHeight)).P(3).Bg(colChrome).TextColor(colOnChrome).Child(
		el.Div().ID("ssh-tab-scroll").W(el.Dp(0)).Grow().ScrollX().Child(row),
	)
}
func (a *App) sshNewTabDialog(cx *el.Context) el.Element {
	w, h := cx.ViewportSize()
	if a.sshNewTabHost != nil {
		return a.sshNewTabModeDialog(cx)
	}
	list := el.Div().ScrollY().MaxH(el.Dp(max(80, h-230))).Gap(8)
	count := 0
	for _, c := range a.store.List() {
		if c.Proto != connection.ProtocolSSH {
			continue
		}
		count++
		list.Child(control().Name("Open SSH host: "+c.Title()).NoShrink().Rounded(8).P(12).Bg(colGround).OnClick(func() { host := c; a.sshNewTabHost = &host; a.loadSSHSessionDetails() }).Child(el.Text(c.Title()).TextSize(15).Medium(), el.Text(c.User+" @ "+c.Host).TextSize(12).TextColor(colMuted)))
	}
	if count == 0 {
		list.Child(el.Text("Add an SSH connection to open a terminal tab.").TextSize(14))
	}
	return el.Div().Name("New SSH tab dialog").W(el.Dp(min(480, w-32))).MaxH(el.Dp(h-32)).P(20).Gap(16).Rounded(14).Bg(colSurface).TextColor(colInk).Child(
		el.Text("New SSH tab").TextSize(20).Bold(), list,
		prominentGlass(control().Name("Add SSH connection").P(12).Rounded(22).TextColor(colSurface).Center(), colAccent).
			OnClick(func() { a.sshNewTab = false; a.openEditor(connection.Profile{Proto: connection.ProtocolSSH}) }).Child(el.Text("Add SSH connection").TextSize(14)),
		regularGlass(control().Name("Cancel new SSH tab").P(10).Rounded(22).Center()).
			OnClick(func() { a.sshNewTab = false }).Child(el.Text("Cancel").TextSize(14)),
	)
}
func (s *sessionView) sshFailureView() el.Element {
	return el.Div().Grow().Bg(colChrome).TextColor(colOnChrome).Center().P(24).Gap(16).Child(el.Text(s.conn.Title()).TextSize(20).Bold(), el.Text(s.sshEnded).TextSize(14),
		darkGlass(control().Name("Reconnect SSH tab").P(12).Rounded(22)).
			OnClick(s.reconnectSSH).Child(el.Text("Reconnect").TextSize(14)),
		darkGlass(control().Name("Close SSH tab").P(12).Rounded(22)).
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
	action := func(label, title, detail string, fn func()) el.Element {
		return control().Name(label).NoShrink().P(12).Gap(6).Rounded(10).Bg(colGround).Border(1, colLine).OnClick(fn).Child(el.Text(title).TextSize(14).Medium(), el.Text(detail).TextSize(11).TextColor(colMuted))
	}
	content := el.Div().Gap(12).Child(el.Div().Grid(2).Gap(8).Child(
		action("Ordinary SSH tab", "Temporary terminal", "A fresh SSH shell", func() { a.openChosenSSHTab(c, "plain", "") }),
		action("New persistent tab", "Persistent terminal", "Mac/Linux · no tmux required", func() { a.openChosenSSHTab(c, "new", "") }),
	))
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
	content.Child(el.Text("Persistent terminals install a small helper in ~/.mirage over SSH. Detached sessions expire after 24 hours. Existing tmux sessions are separate and unchanged.").TextSize(12).TextColor(colMuted), a.sshSessionCards(cx, c, names))

	return el.Div().Name("New SSH tab mode dialog").W(el.Dp(min(480, w-32))).MaxH(el.Dp(h-32)).P(20).Gap(12).Rounded(14).Bg(colSurface).TextColor(colInk).Child(
		el.Text("Open terminal").TextSize(20).Bold(), el.Text(c.Title()+" · "+c.User+" @ "+c.Host).TextSize(12).TextColor(colMuted),
		el.Div().ScrollY().MaxH(el.Dp(max(80, h-240))).Child(content),
		el.Div().Row().Gap(12).Child(
			control().Name("Back to SSH hosts").P(10).OnClick(func() { a.sshNewTabHost = nil }).Child(el.Text("Back").TextSize(14)),
			el.Div().Grow(),
			control().Name("Cancel new SSH tab").P(10).OnClick(func() { a.sshNewTab = false; a.sshNewTabHost = nil }).Child(el.Text("Cancel").TextSize(14)),
		),
	)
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
