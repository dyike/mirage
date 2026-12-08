package ui

import (
	"context"
	"strings"

	"github.com/dyike/mirage/internal/connection"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
)

type rdpCertificatePrompt struct {
	a           *App
	s           *sessionView
	ctx         context.Context
	fingerprint string
	result      chan bool
	err         string
	finished    bool // UI frame lock owns the entire prompt
}

func (a *App) confirmServerIdentity(s *sessionView, ctx context.Context, fingerprint string) bool {
	p := &rdpCertificatePrompt{a: a, s: s, ctx: ctx, fingerprint: fingerprint, result: make(chan bool, 1)}
	core.Update(func() {
		if !a.identitySessionAlive(s) || ctx.Err() != nil {
			p.resolve(false)
			return
		}
		if s.sshIdentity != nil {
			s.sshIdentity.resolve(false)
		}
		s.sshIdentity = p
		if a.sess == s {
			a.certificate = p
		}
	})
	select {
	case accepted := <-p.result:
		return accepted && ctx.Err() == nil
	case <-ctx.Done():
		core.Update(func() { p.resolve(false) })
		return false
	}
}

func (p *rdpCertificatePrompt) resolve(accept bool) {
	if p.finished {
		return
	}
	accept = accept && p.ctx.Err() == nil && p.a.identitySessionAlive(p.s)
	if accept {
		if p.a.store != nil && p.s.conn.ID != "" {
			c, ok := p.a.store.Get(p.s.conn.ID)
			if !ok || c.Host != p.s.conn.Host || c.Proto != p.s.conn.Proto || (c.RDPCert != p.s.conn.RDPCert && c.RDPCert != p.fingerprint || c.SSHHostKey != p.s.conn.SSHHostKey && c.SSHHostKey != p.fingerprint || c.VNCFingerprint != p.s.conn.VNCFingerprint && c.VNCFingerprint != p.fingerprint) {
				p.err = "The saved connection changed. Cancel and connect again."
				return
			}
			if p.s.conn.Proto == connection.ProtocolSSH {
				c.SSHHostKey = p.fingerprint
			} else if c.Proto == connection.ProtocolVNC || c.Proto == connection.ProtocolMac {
				c.VNCFingerprint = p.fingerprint
			} else {
				c.RDPCert = p.fingerprint
			}
			if _, err := p.a.store.Put(c); err != nil {
				p.err = "Couldn't save certificate: " + err.Error()
				return
			}
		}
		if p.s.conn.Proto == connection.ProtocolSSH {
			p.s.conn.SSHHostKey = p.fingerprint
		} else if p.s.conn.Proto == connection.ProtocolVNC || p.s.conn.Proto == connection.ProtocolMac {
			p.s.conn.VNCFingerprint = p.fingerprint
		} else {
			p.s.conn.RDPCert = p.fingerprint
		}
	}
	p.finished = true
	if p.s.sshIdentity == p {
		p.s.sshIdentity = nil
	}
	if p.a.certificate == p {
		p.a.certificate = nil
	}
	p.result <- accept
}

func fingerprintText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(strings.ToUpper(s[i:min(i+2, len(s))]))
	}
	return b.String()
}

func (p *rdpCertificatePrompt) Render(cx *el.Context) el.Element {
	w, h := cx.ViewportSize()
	title, detail := "Trust remote computer?", "Compare this SHA-256 fingerprint with the remote computer before connecting."
	if p.s.trustedFingerprint() != "" {
		title = "Remote certificate changed"
		detail = "This certificate differs from the saved certificate. Verify the change with the remote computer's administrator."
	}
	if p.s.conn.Proto == connection.ProtocolSSH {
		title = "Trust SSH host key?"
		if p.s.trustedFingerprint() != "" {
			title = "SSH host key changed"
		}
		detail = "Compare this SHA-256 host key fingerprint with your server before trusting it."
	}
	if p.s.conn.Proto == connection.ProtocolVNC || p.s.conn.Proto == connection.ProtocolMac {
		title = "Trust VNC server identity?"
		if p.s.trustedFingerprint() != "" {
			title = "VNC server identity changed"
		}
		detail = "Compare this SHA-256 certificate or RSA key fingerprint with your server before trusting it."
	}
	form := el.Div().W(el.Dp(min(500, w-32))).MaxH(el.Dp(h-32)).ScrollY().P(24).Gap(16).Rounded(16).Bg(colSurface).TextColor(colInk).Child(
		el.Text(title).TextSize(20).Bold(), el.Text(p.s.conn.Host).TextSize(15), el.Text(detail).TextSize(14),
		el.Text("New fingerprint").TextSize(13).Medium(), el.Text(p.displayFingerprint(p.fingerprint)).TextSize(13).Mono(),
	)
	if p.s.trustedFingerprint() != "" {
		form.Child(el.Text("Saved fingerprint").TextSize(13).Medium(), el.Text(p.displayFingerprint(p.s.trustedFingerprint())).TextSize(13).Mono().TextColor(colMuted))
	}
	if p.err != "" {
		form.Child(el.Text(p.err).TextSize(13))
	}
	return form.Child(el.Div().Row().Gap(10).Justify(el.End).Child(
		regularGlass(control().ID("cert-reject").H(el.Dp(44)).Px(18).Rounded(22).Center()).
			Name("Reject certificate").OnClick(func() { p.resolve(false) }).Child(el.Text("Cancel").TextSize(15)),
		prominentGlass(control().ID("cert-trust").H(el.Dp(44)).Px(18).Rounded(22).TextColor(colWhite).Center(), colAccent).
			Name("Trust certificate").OnClick(func() { p.resolve(true) }).Child(el.Text("Trust and connect").TextSize(15).Medium()),
	))
}

func (p *rdpCertificatePrompt) displayFingerprint(value string) string {
	if p.s.conn.Proto == connection.ProtocolSSH {
		return value
	}
	return fingerprintText(value)
}

func (a *App) identitySessionAlive(s *sessionView) bool {
	if s.conn.Proto == connection.ProtocolSSH {
		return a.hasSSHTab(s) && s.sshEnded == ""
	}
	return a.hasSession(s)
}
