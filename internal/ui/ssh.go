package ui

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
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
				if posted.CompareAndSwap(false, true) {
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
			core.Update(func() { a.fail(s, err) })
			return
		}
		core.Update(func() {
			if !a.hasSSHTab(s) || s.sshEnded != "" {
				terminal.Close()
				return
			}
			s.terminal = terminal
			s.terminalView = &terminalView{session: s, terminal: terminal, focusRequested: a.sess == s}
			s.connecting = false
			s.name = s.conn.Title()
			s.started = time.Now()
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
	terminal := el.Div().Grow().P(8).Child(el.Widget(s.terminalView).Grow())
	if s.terminalView.selected {
		terminal.Child(s.sshSelectionBar(cx))
	}
	root := el.Div().Grow().Bg(s.terminalView.palette().background).Child(terminal)
	if s.sshEnded != "" {
		root.Child(el.Div().Row().P(10).Gap(12).Bg(colChrome).TextColor(colOnChrome).Child(el.Text(s.sshEnded).TextSize(13).Grow(), button("ssh-reconnect", "Reconnect", "refresh", s.reconnectSSH)))
	}
	if s.notice != "" {
		root.Child(el.Text(s.notice).TextSize(12).TextColor(colOnChrome).Bg(colChrome).P(8))
	}
	root.Child(s.sshKeyBar(cx))
	return root
}

func (s *sessionView) trustedFingerprint() string {
	if s.conn.Proto == connection.ProtocolSSH {
		return s.conn.SSHHostKey
	}
	return s.conn.RDPCert
}

func (s *sessionView) sshHeader(cx *el.Context) el.Element {
	bar := el.Div().Name("SSH toolbar").Row().NoShrink().H(el.Dp(44)).Px(8).Gap(6).Items(el.Center).Bg(colChrome).TextColor(colOnChrome)
	if s.a.desktop && !s.a.titleNavigation {
		bar.Child(s.a.lib.sessionSidebarToggle(cx))
	}
	width, _ := cx.ViewportSize()
	extent := s.a.lib.sessionSidebarExtent(cx, width)
	if extent > 50 {
		bar.Child(el.Div().W(el.Dp(extent - 50)).NoShrink())
	}
	bar.Child(el.Div().W(el.Dp(0)).Grow().Child(s.a.sshTabBar(cx)))
	// Keep disconnect reachable even when the other actions need to scroll.
	bar.Child(control().ID("ssh-disconnect").Name("Disconnect").NoShrink().Size(el.Dp(40)).Rounded(8).Center().CursorPointer().OnClick(s.a.disconnect).Child(icon(cx, "disconnect", 20, colOnChrome)))
	return bar
}
