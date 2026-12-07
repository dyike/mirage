package ui

import (
	"slices"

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
		if isSSHSession(old) {
			a.saveSSHKeyboard(old)
		}
		old.cancelDockPress()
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
	if isSSHSession(s) {
		a.applySSHKeyboard(s)
	}
	a.updateSessionRendering()
	if a.keyboardCapture != nil {
		a.keyboardCapture(false)
	}
	a.certificate = s.sshIdentity
	if s.terminalView != nil {
		if a.desktop || !s.keyboardCollapsed {
			s.terminalView.focusRequested = true
		}
	} else if !s.connecting && s.screen != nil && (a.desktop || !s.keyboardCollapsed) {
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
	return control().Name("Switch sessions").H(el.Dp(36)).Px(8).Rounded(8).Bg(colChromeKey).TextColor(colOnChrome).Center().OnClick(a.openSessionPicker).Child(el.Text("Sessions").TextSize(11).Medium())
}

func (a *App) updateSessionRendering() {
	for _, s := range a.allSessions() {
		if s.screen != nil {
			visible := s == a.sess && !a.inBackground
			if !a.desktop && !visible && s.client != nil {
				s.client.StopMicrophone()
			}
			s.screen.setRendering(visible)
		}
	}
}
