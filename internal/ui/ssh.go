package ui

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/motion"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
)

func (a *App) dialSSH(s *sessionView, ctx context.Context) {
	profile, password := s.conn, s.password
	go func() {
		defer close(s.ended)
		defer s.cancel()
		var posted atomic.Bool
		opts := session.TerminalOptions{
			ConfirmHostKey: func(ctx context.Context, fingerprint string) bool {
				return a.confirmServerIdentity(s, ctx, fingerprint)
			},
			Changed: func() {
				if !s.screen.renderSuspended.Load() && posted.CompareAndSwap(false, true) {
					core.Update(func() { posted.Store(false) })
				}
			},
		}
		cfg, tunneled, err := a.tunnelFor(profile)
		if err == nil && tunneled {
			var release func()
			opts.Dialer, release, err = a.acquireTunnel(ctx, cfg)
			if err == nil {
				defer release()
			}
		}
		if err != nil {
			core.Update(func() { a.fail(s, err) })
			return
		}
		terminal, err := session.DialTerminal(ctx, profile, password, opts)
		if err != nil {
			if tunneled {
				a.tunnels.Invalidate(cfg.ID)
			}
			core.Update(func() { a.fail(s, err) })
			return
		}
		core.Update(func() {
			if !a.hasSSHTab(s) || s.sshEnded != "" {
				terminal.Close()
				return
			}
			s.terminal = terminal
			s.terminalView = &terminalView{session: s, terminal: terminal, focusRequested: a.desktop && a.sess == s}
			a.applySSHKeyboard(s)
			s.connecting = false
			s.name = s.conn.Title()
			s.started = time.Now()
			// Keep the last successful identity available across app restarts,
			// while retaining the user's saved new-tab policy.
			if saved, ok := a.store.Get(s.conn.ID); ok && s.conn.SSHKeepSession && saved.Host == s.conn.Host && saved.User == s.conn.User && saved.Tunnel == s.conn.Tunnel && saved.SSHSession != s.conn.SSHSession {
				saved.SSHSession = s.conn.SSHSession
				if _, err := a.store.Put(saved); err != nil {
					s.notice = "Could not save session name: " + err.Error()
				}
			}
			a.store.Touch(s.conn.ID)
		})
		err = terminal.Wait()
		core.Update(func() {
			if !a.hasSSHTab(s) {
				return
			}
			message := "SSH session ended."
			if err != nil {
				message = "SSH disconnected: " + err.Error()
			}
			a.finishSSHTab(s, message)
		})
	}()
}

func (s *sessionView) sshSession(cx *el.Context) el.Element {
	if s.a.keyboardCapture != nil {
		s.a.keyboardCapture(false)
	}
	button := func(id, label, ic string, fn func()) el.Element {
		return sessionAction(cx, id, label, ic, false, 40, 14, 18, fn)
	}
	if s.a.inPiP() {
		return el.Div().Grow().Bg(s.terminalView.palette().background).P(4).Child(el.Widget(s.terminalView).Grow())
	}
	if s.imagePreview != nil {
		cx.Overlay("terminal-image", el.Modal(s.imagePreview.render(cx, s)).OnDismiss(s.closeImagePreview))
	}
	grid := el.Div().Grow().Child(el.Widget(s.terminalView).Grow())
	terminal := el.Div().Name("Terminal canvas").Grow().Px(14).Py(10).Child(grid)
	if !s.a.desktop {
		padBottom := 10 + s.a.safeBottom
		if !s.keyboardCollapsed && s.sshEnded == "" {
			padBottom = 6
		}
		targetOffset := float32(0)
		if s.desktopTopBarVisible() {
			targetOffset = 44
		}
		s.terminalView.topSlideDp = s.sshTopMotion.To(cx, targetOffset, motion.Tween(220*time.Millisecond, motion.EaseOut))
		// Keep terminal height constant so hiding/showing the top bar never
		// sends SIGWINCH (zero flicker); terminalView slides smoothly via GPU offset.
		terminal.Pl(max(14, s.a.safeLeft)).Pr(max(14, s.a.safeRight)).Pt(10 + s.a.safeTop).Pb(padBottom)
	}
	if s.terminalView.selected {
		grid.Child(s.sshSelectionBar(cx))
	}
	root := el.Div().Grow().Bg(s.terminalView.palette().background)
	if s.a.desktop && s.desktopKeys && s.sshEnded == "" {
		root.Child(s.desktopKeyRow(cx))
	}
	root.Child(terminal)
	if s.sshEnded != "" {
		root.Child(el.Div().Row().P(10).Gap(12).Bg(colChrome).TextColor(colOnChrome).Child(el.Text(s.sshEnded).TextSize(13).Grow(), button("ssh-reconnect", "Reconnect", "refresh", s.reconnectSSH)))
	}
	// Keep input hints separate from persistent session errors. The deadline
	// also expires while this tab is hidden and its render timer is inactive.
	message := s.notice
	if message == "" && s.inputHint != "" && cx.Now().Before(s.inputHintUntil) {
		message = s.inputHint
		cx.After(s.inputHintUntil, inputHintDuration, func() {})
	}
	if message != "" {
		root.Child(el.Text(message).TextSize(12).TextColor(colOnChrome).Bg(colChrome).P(8))
	}
	if !s.a.desktop && s.sshEnded == "" {
		if s.keyboardCollapsed {
			root.Child(s.keyboardButton(cx))
		} else {
			root.Child(s.keyboardDock(cx))
		}
	}
	return root
}

func (s *sessionView) trustedFingerprint() string {
	if s.conn.Proto == connection.ProtocolSSH {
		return s.conn.SSHHostKey
	}
	if s.conn.Proto == connection.ProtocolVNC || s.conn.Proto == connection.ProtocolMac {
		return s.conn.VNCFingerprint
	}
	return s.conn.RDPCert
}

func (s *sessionView) sshHeader(cx *el.Context) el.Element {
	return s.sessionHeader(cx, s.a.sshTabBar(cx))
}
