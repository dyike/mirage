package ui

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
	cryptossh "golang.org/x/crypto/ssh"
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
			a.handleSSHWaitDone(s, err)
		})
	}()
}

// isCleanSSHExit reports whether terminal.Wait ended because the remote shell
// exited normally (exit / Ctrl+D, with either zero or non-zero exit status)
// rather than due to a transport disconnect or session detach.
func isCleanSSHExit(err error) bool {
	if err == nil {
		return true
	}
	var exitErr *cryptossh.ExitError
	return errors.As(err, &exitErr)
}

func (a *App) handleSSHWaitDone(s *sessionView, err error) {
	if !a.hasSSHTab(s) || s.sshEnded != "" {
		return
	}
	if isCleanSSHExit(err) {
		a.closeSSHTab(s)
		return
	}
	a.finishSSHTab(s, "SSH disconnected: "+err.Error())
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
	grid := el.Div().Name("Terminal grid").Grow().Child(el.Widget(s.terminalView).Grow())
	terminal := el.Div().Name("Terminal canvas").Grow().Px(14).Py(10)
	if shift := s.terminalKeyBarShift(cx); shift > 0 {
		terminal.Child(el.Div().Grow().Decorate(func(gtx core.C, draw func()) {
			defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
			draw()
		}).Child(grid.Translate(0, -shift)))
	} else {
		terminal.Child(grid)
	}
	if !s.a.desktop {
		padBottom := 10 + s.a.safeBottom
		if !s.keyboardCollapsed && s.sshEnded == "" && !s.overlayKeys() {
			padBottom = 6
		}
		// Overlay the floating top tab bar directly over the terminal without
		// shifting the canvas so showing or hiding chrome never bounces content.
		terminal.Pl(max(14, s.a.safeLeft)).Pr(max(14, s.a.safeRight)).Pt(10 + s.a.safeTop).Pb(padBottom)
	}
	if s.terminalView.selected {
		grid.Child(s.sshSelectionBar(cx))
	}
	root := el.Div().Grow().Bg(s.terminalView.palette().background)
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
