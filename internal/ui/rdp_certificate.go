package ui

import (
	"context"
	"strings"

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

func (a *App) confirmRDPCertificate(s *sessionView, ctx context.Context, fingerprint string) bool {
	p := &rdpCertificatePrompt{a: a, s: s, ctx: ctx, fingerprint: fingerprint, result: make(chan bool, 1)}
	core.Update(func() {
		if a.sess != s || ctx.Err() != nil {
			p.resolve(false)
			return
		}
		if a.certificate != nil {
			a.certificate.resolve(false)
		}
		a.certificate = p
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
	accept = accept && p.ctx.Err() == nil && p.a.sess == p.s
	if accept {
		if p.a.store != nil && p.s.conn.ID != "" {
			c, ok := p.a.store.Get(p.s.conn.ID)
			if !ok || c.Host != p.s.conn.Host || c.RDPCert != p.s.conn.RDPCert {
				p.err = "The saved connection changed. Cancel and connect again."
				return
			}
			c.RDPCert = p.fingerprint
			if _, err := p.a.store.Put(c); err != nil {
				p.err = "Couldn't save certificate: " + err.Error()
				return
			}
		}
		p.s.conn.RDPCert = p.fingerprint
	}
	p.finished = true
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
	if p.s.conn.RDPCert != "" {
		title = "Remote certificate changed"
		detail = "This certificate differs from the saved certificate. Verify the change with the remote computer's administrator."
	}
	form := el.Div().W(el.Dp(min(500, w-32))).MaxH(el.Dp(h-32)).ScrollY().P(24).Gap(16).Rounded(16).Bg(colSurface).TextColor(colInk).Child(
		el.Text(title).TextSize(20).Bold(), el.Text(p.s.conn.Host).TextSize(15), el.Text(detail).TextSize(14),
		el.Text("New fingerprint").TextSize(13).Medium(), el.Text(fingerprintText(p.fingerprint)).TextSize(13).Mono(),
	)
	if p.s.conn.RDPCert != "" {
		form.Child(el.Text("Saved fingerprint").TextSize(13).Medium(), el.Text(fingerprintText(p.s.conn.RDPCert)).TextSize(13).Mono().TextColor(colMuted))
	}
	if p.err != "" {
		form.Child(el.Text(p.err).TextSize(13))
	}
	return form.Child(el.Div().Row().Gap(10).Justify(el.End).Child(
		control().ID("cert-reject").H(el.Dp(44)).Px(18).Rounded(10).Bg(colGround).Center().Name("Reject certificate").OnClick(func() { p.resolve(false) }).Child(el.Text("Cancel").TextSize(15)),
		control().ID("cert-trust").H(el.Dp(44)).Px(18).Rounded(10).Bg(colAccent).TextColor(colSurface).Center().Name("Trust certificate").OnClick(func() { p.resolve(true) }).Child(el.Text("Trust and connect").TextSize(15).Medium()),
	))
}
