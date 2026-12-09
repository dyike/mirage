package ui

import (
	"slices"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

const inactiveDesktopParkTimeout = 2 * time.Minute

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
	a.revealSessionPager()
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
	if s.idleParked && !s.connecting {
		a.wakeIdleParkedSession(s)
	}
}
func (a *App) revealSessionPager() {
	a.pagerVisibleUntil = time.Now().Add(3 * time.Second)
	a.pagerRevealRev++
}

func (a *App) stepActiveSession(delta int) {
	list := a.allSessions()
	if len(list) < 2 {
		return
	}
	idx := slices.Index(list, a.sess)
	if idx < 0 {
		idx = 0
	}
	next := (idx + delta) % len(list)
	if next < 0 {
		next += len(list)
	}
	a.selectSession(list[next])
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
	now := time.Now()
	for _, s := range a.allSessions() {
		visible := s == a.sess && !a.inBackground
		if visible {
			s.hiddenSince = time.Time{}
		} else if s.hiddenSince.IsZero() {
			s.hiddenSince = now
		}
		if s.client != nil {
			if !a.desktop && !visible {
				s.client.StopMicrophone()
			}
			s.client.SetPaused(!visible)
		}
		if s.screen != nil {
			s.screen.setRendering(visible)
		}
	}
}

// parkIdleDesktopSessions closes hidden desktop streams that have been inactive
// beyond inactiveDesktopParkTimeout, keeping their pager slot intact so swiping
// back seamlessly reconnects without draining battery while unused.
func (a *App) parkIdleDesktopSessions(now time.Time) bool {
	changed := false
	for _, s := range a.allSessions() {
		if s == a.sess || s.conn.Proto == connection.ProtocolSSH || s.idleParked || s.connecting || s.client == nil {
			continue
		}
		if s.hiddenSince.IsZero() {
			s.hiddenSince = now
			continue
		}
		if now.Sub(s.hiddenSince) < inactiveDesktopParkTimeout {
			continue
		}
		client := s.client
		s.client = nil
		s.idleParked = true
		go client.Close()
		changed = true
	}
	if changed {
		a.updateKeepAlive()
	}
	return changed
}

func (a *App) wakeIdleParkedSession(s *sessionView) {
	profile, password := s.conn, s.password
	s.idleParked = false
	a.forgetSession(s)
	if a.sess == s {
		a.sess = nil
	}
	if password != "" || !profile.Remember {
		a.dial(profile, password)
		return
	}
	a.connect(profile)
}
