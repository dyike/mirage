package ui

import (
	"fmt"
	"slices"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

const sshTabHeight = 32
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
		if s.terminalView != nil {
			s.terminalView.keyboard = old.terminalView.keyboard
		}
	}
	a.sess = s
	a.sshRevealTab = true
	if s.terminalView != nil {
		s.terminalView.focusRequested = true
	}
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
	if a.sshRevealTab {
		cx.ScrollToX("ssh-tab-scroll", float32(max(0, slices.Index(a.sshTabList(), a.sess)))*(sshTabWidth+4))
		a.sshRevealTab = false
	}
	row := el.Div().Row().Gap(4).NoShrink()
	for i, s := range a.sshTabList() {
		label := fmt.Sprintf("%d · %s", i+1, s.conn.Title())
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
		tab.Child(control().ID(id).Name("SSH tab: "+label).Selected(a.sess == s).W(el.Dp(110)).H(el.Dp(26)).Px(8).Center().OnClick(func() { a.activateSSHTab(s) }).Child(el.Text(label).TextSize(12).MaxLines(1)),
			control().ID(id+"-close").Name("Close SSH tab: "+label).W(el.Dp(24)).H(el.Dp(26)).Center().OnClick(func() { a.closeSSHTab(s) }).Child(el.Text("×").TextSize(16)))
		row.Child(tab)
	}
	row.Child(control().ID("ssh-new-tab").Name("New SSH tab").Size(el.Dp(26)).NoShrink().Center().Rounded(6).Bg(colChromeKey).OnClick(func() { a.sshNewTab = true }).Child(el.Text("+").TextSize(18)))
	return el.Div().Name("SSH tabs").Row().NoShrink().H(el.Dp(sshTabHeight)).P(3).Bg(colChrome).TextColor(colOnChrome).Child(
		el.Div().ID("ssh-tab-scroll").W(el.Dp(0)).Grow().ScrollX().Child(row),
	)
}
func (a *App) sshNewTabDialog(cx *el.Context) el.Element {
	w, h := cx.ViewportSize()
	list := el.Div().ScrollY().MaxH(el.Dp(max(80, h-230))).Gap(8)
	count := 0
	for _, c := range a.store.List() {
		if c.Proto != connection.ProtocolSSH {
			continue
		}
		count++
		list.Child(control().Name("Open SSH host: "+c.Title()).NoShrink().Rounded(8).P(12).Bg(colGround).OnClick(func() { a.sshNewTab = false; a.connect(c) }).Child(el.Text(c.Title()).TextSize(15).Medium(), el.Text(c.User+" @ "+c.Host).TextSize(12).TextColor(colMuted)))
	}
	if count == 0 {
		list.Child(el.Text("Add an SSH connection to open a terminal tab.").TextSize(14))
	}
	return el.Div().Name("New SSH tab dialog").W(el.Dp(min(480, w-32))).MaxH(el.Dp(h-32)).P(20).Gap(16).Rounded(14).Bg(colSurface).TextColor(colInk).Child(
		el.Text("New SSH tab").TextSize(20).Bold(), list,
		control().Name("Add SSH connection").P(12).Rounded(8).Bg(colAccent).TextColor(colSurface).Center().OnClick(func() { a.sshNewTab = false; a.openEditor(connection.Profile{Proto: connection.ProtocolSSH}) }).Child(el.Text("Add SSH connection").TextSize(14)),
		control().Name("Cancel new SSH tab").P(10).Center().OnClick(func() { a.sshNewTab = false }).Child(el.Text("Cancel").TextSize(14)),
	)
}
func (s *sessionView) sshFailureView() el.Element {
	return el.Div().Grow().Bg(colChrome).TextColor(colOnChrome).Center().P(24).Gap(16).Child(el.Text(s.conn.Title()).TextSize(20).Bold(), el.Text(s.sshEnded).TextSize(14),
		control().Name("Reconnect SSH tab").P(12).Bg(colChromeKey).Rounded(8).OnClick(s.reconnectSSH).Child(el.Text("Reconnect").TextSize(14)),
		control().Name("Close SSH tab").P(12).Bg(colChromeKey).Rounded(8).OnClick(func() { s.a.closeSSHTab(s) }).Child(el.Text("Close tab").TextSize(14)))
}
