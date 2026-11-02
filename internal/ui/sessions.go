package ui

import (
	"slices"
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

func (a *App) allSessions() []*sessionView {
	result := slices.Clone(a.sessions)
	for _, s := range append(slices.Clone(a.sshTabs), a.sess) {
		if s != nil && !slices.Contains(result, s) {
			result = append(result, s)
		}
	}
	return result
}
func (a *App) hasSession(s *sessionView) bool { return a.sess == s || slices.Contains(a.sessions, s) }
func (a *App) trackSession(s *sessionView) {
	if a.sess != nil && !slices.Contains(a.sessions, a.sess) {
		a.sessions = append(a.sessions, a.sess)
	}
	if !slices.Contains(a.sessions, s) {
		a.sessions = append(a.sessions, s)
	}
}
func (a *App) forgetSession(s *sessionView) {
	a.sessions = slices.DeleteFunc(a.sessions, func(v *sessionView) bool { return v == s })
}
func (a *App) selectSession(s *sessionView) {
	if old := a.sess; old != nil && old != s {
		if old.screen != nil {
			old.screen.releaseAll()
			old.screen.focused = false
		}
		if old.terminalView != nil {
			old.terminalView.focused = false
			old.terminalView.ime = terminalIME{}
		}
	}
	a.sess = s
	a.updateSessionRendering()
	if a.keyboardCapture != nil {
		a.keyboardCapture(false)
	}
	a.certificate = s.sshIdentity
	if s.terminalView != nil {
		s.terminalView.focusRequested = true
	} else if !s.connecting && s.screen != nil {
		s.screen.focusKeyboard()
	}
	if a.lib != nil {
		a.lib.sessionTarget = nil
	}
}
func (a *App) selectRemainingSession() {
	if a.sess != nil {
		return
	}
	if list := a.allSessions(); len(list) > 0 {
		a.selectSession(list[len(list)-1])
	}
}
func (a *App) openOrSelectSession(c connection.Profile) {
	for _, s := range a.allSessions() {
		if c.ID != "" && s.conn.ID == c.ID {
			a.selectSession(s)
			return
		}
	}
	a.connect(c)
}
func (a *App) sessionPickerButton() el.Element {
	return control().Name("Switch sessions").H(el.Dp(36)).Px(8).Rounded(8).Bg(colChromeKey).TextColor(colOnChrome).Center().OnClick(func() { a.sessionPicker = true }).Child(el.Text("Sessions").TextSize(11).Medium())
}
func (a *App) sessionPickerDialog(cx *el.Context) el.Element {
	w, h := cx.ViewportSize()
	list := el.Div().Gap(8)
	for _, s := range a.allSessions() {
		state := "Connected"
		if s.connecting {
			state = "Connecting"
		}
		if s.sshEnded != "" {
			state = "Disconnected"
		}
		if s == a.sess {
			state += " · Current"
		}
		title, detail := s.conn.Title(), s.conn.Host
		if s.conn.Proto == connection.ProtocolSSH {
			title, detail = s.terminalTabDetails()
			if detail == "" {
				detail = s.conn.Host
			}
		}
		list.Child(control().Name("Activate session: "+s.conn.Title()).P(12).Rounded(10).Bg(colGround).OnClick(func() { a.sessionPicker = false; a.selectSession(s) }).Child(
			el.Text(title).TextSize(15).Medium(), el.Text(strings.ToUpper(s.conn.Proto)+" · "+state).TextSize(11).TextColor(colMuted), el.Text(detail).TextSize(12).TextColor(colMuted),
		))
	}
	list.Child(el.Text("Open connection").TextSize(13).Medium().Pt(12))
	for _, c := range a.store.List() {
		list.Child(control().Name("Open connection: "+c.Title()).P(12).Rounded(8).Bg(colGround).OnClick(func() {
			a.sessionPicker = false
			if c.Proto == connection.ProtocolSSH {
				host := c
				a.sshNewTab = true
				a.sshNewTabHost = &host
				a.loadSSHSessionDetails()
			} else {
				a.openOrSelectSession(c)
			}
		}).Child(el.Text(c.Title()).TextSize(14), el.Text(strings.ToUpper(c.Proto)+" · "+c.Host).TextSize(11).TextColor(colMuted)))
	}
	return el.Div().Name("Session switcher").W(el.Dp(min(480, w-32))).MaxH(el.Dp(h-32)).P(20).Gap(12).Rounded(14).Bg(colSurface).TextColor(colInk).Child(
		el.Text("Sessions").TextSize(20).Bold(), el.Div().ScrollY().MaxH(el.Dp(max(80, h-180))).Child(list),
		control().Name("Close session switcher").P(10).Center().OnClick(func() { a.sessionPicker = false }).Child(el.Text("Done").TextSize(14)),
	)
}

func (a *App) updateSessionRendering() {
	for _, s := range a.allSessions() {
		if s.screen != nil {
			s.screen.setRendering(s == a.sess && !a.inBackground)
		}
	}
}
