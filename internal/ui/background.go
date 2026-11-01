package ui

import (
	"github.com/dyike/mirage/internal/connection"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
)

func (a *App) setKeepAlive(active bool) {
	if a.keepAlive == nil || a.keepAliveActive == active {
		return
	}
	if err := a.keepAlive(active); err != nil {
		if a.sess != nil {
			a.sess.notice = "Background connection protection unavailable: " + err.Error()
		}
		return
	}
	a.keepAliveActive = active
}

func (a *App) updateKeepAlive() {
	active := a.pending != nil || a.sess != nil && a.sess.conn.Proto != connection.ProtocolSSH
	for _, s := range a.sshTabList() {
		if s.sshEnded == "" {
			active = true
		}
	}
	a.setKeepAlive(active)
}

func (a *App) pollBackground(cx *el.Context) {
	if a.backgroundState == nil || (a.sess == nil && a.parked == nil && a.pending == nil) {
		return
	}
	cx.Poll(&a.inBackground, 250*time.Millisecond, func() bool {
		background, expired := a.backgroundState()
		return a.backgroundChanged(background, expired)
	})
}

func (a *App) backgroundChanged(background, expired bool) bool {
	wasBackground := a.inBackground
	a.inBackground = background
	if background && !wasBackground && a.sess != nil {
		// A second app switch cancels the previous return's health probe.
		a.sess.resumeGeneration++
		a.sess.resumeChecking = false
	}
	changed := false
	if expired {
		if a.pending != nil {
			a.parked = a.pending.previous
			a.cancelReconnect()
			a.updateKeepAlive()
			changed = true
		}
		if s := a.sess; s != nil && s.conn.Proto == connection.ProtocolSSH {
			for _, tab := range a.sshTabList() {
				if tab.sshEnded != "" {
					continue
				}
				a.finishSSHTab(tab, "SSH connection closed after the background time limit. Reconnect to start a new shell.")
				if tab.cancel != nil {
					tab.cancel()
				}
				if tab.terminal != nil {
					go tab.terminal.Close()
				}
			}
			changed = true
		} else if s := a.sess; s != nil {
			a.parkSession(s)
			changed = true
		}
	}
	if !background && (wasBackground || a.parked != nil) {
		a.activateSession()
		changed = true
	}
	return changed
}

func (a *App) parkSession(s *sessionView) {
	if a.sess != s {
		return
	}
	a.cancelReconnect()
	s.next = nil
	a.sess, a.parked = nil, s
	a.status = "Connection paused while the app was in the background."
	if s.connecting {
		s.cancel()
	} else if s.terminal != nil {
		go s.terminal.Close()
	} else if s.client != nil {
		go s.client.Close()
	}
	a.updateKeepAlive()
}

// A short app switch preserves the session. Ask for a fresh picture and only
// replace the connection if it no longer receives data after that request.
func (a *App) activateSession() {
	if a.parked != nil {
		previous := a.parked
		if previous.ended != nil {
			select {
			case <-previous.ended:
			default:
				if !previous.resumeChecking {
					previous.resumeChecking = true
					go func() {
						<-previous.ended
						core.Update(func() {
							previous.resumeChecking = false
							if a.parked == previous && !a.inBackground {
								a.activateSession()
							}
						})
					}()
				}
				return
			}
		}
		a.parked = nil
		a.redial(previous, previous.conn)
		return
	}
	s := a.sess
	if s == nil || s.connecting || s.client == nil || s.next != nil || s.resumeChecking {
		return
	}
	s.resumeChecking = true
	s.resumeGeneration++
	generation := s.resumeGeneration
	client, received := s.client, s.client.ReceivedBytes()
	go func() { _ = client.Refresh() }()
	time.AfterFunc(3*time.Second, func() {
		core.Update(func() {
			if a.sess != s || s.client != client || s.resumeGeneration != generation {
				return
			}
			s.resumeChecking = false
			if !a.inBackground && client.ReceivedBytes() == received {
				a.resumeSession()
			}
		})
	})
}
