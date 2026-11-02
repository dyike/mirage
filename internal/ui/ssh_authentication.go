package ui

import (
	"errors"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/nativefield"
	sshclient "github.com/dyike/mirage/internal/ssh"
	"strings"
)

func (e *editor) sshAuthentication() el.Element {
	choices := el.Div().Grid(3).Gap(4).P(12)
	for _, v := range []struct{ id, label string }{{connection.SSHAuthPassword, "Password"}, {connection.SSHAuthPrivateKey, "Private key"}, {connection.SSHAuthKerberos, "Kerberos"}} {
		choices.Child(choiceControl(e.c.SSHAuthMethod() == v.id, false).ID("ssh-auth-" + v.id).Name("Authentication: " + v.label).H(el.Dp(40)).Rounded(7).Center().CursorPointer().OnClick(func() {
			if e.c.SSHAuthMethod() == v.id {
				return
			}
			e.c.SSHAuth = v.id
			e.password = ""
			e.remember.SetValue(false)
		}).Child(el.Text(v.label).TextSize(13)))
	}
	return el.Div().Child(el.Text("Authentication").TextSize(13).TextColor(colMuted).Px(16).Pt(12), choices)
}
func (e *editor) kerberosConfiguration(cx *el.Context) el.Element {
	return el.Div().P(16).Gap(8).Child(
		el.Text("krb5.conf").TextSize(13).Medium(),
		e.a.localField(cx, "ed-krb5-config", &e.c.KerberosConfig, el.TextArea().AutoGrow(5, 10).Mono().TextSize(12).P(10).Bg(colGround).Rounded(8), nativefield.Style{Label: "krb5.conf", Hint: "Paste the contents of your krb5.conf, including [libdefaults] and [realms] with kdc entries.", Multiline: true, Mono: true, Size: 12, Padding: 10}, nil),
		el.Text("Obtain a ticket using your principal and password, then authenticate to SSH with Kerberos. Tickets stay in memory for this login. SSH username may differ from the principal.").TextSize(12).TextColor(colMuted),
	)
}
func (e *editor) validateSSHAuthentication() error {
	if e.c.SSHKeepSession {
		if err := sshclient.ValidateSessionName(e.c.SSHSession); err != nil {
			return err
		}
	}
	switch e.c.SSHAuthMethod() {
	case connection.SSHAuthPassword:
		return nil
	case connection.SSHAuthPrivateKey:
		if strings.TrimSpace(e.c.SSHKeyFile) == "" {
			return errors.New("Choose a private key file.")
		}
		return nil
	case connection.SSHAuthKerberos:
		e.c.KerberosPrincipal = strings.TrimSpace(e.c.KerberosPrincipal)
		e.c.KerberosHost = strings.TrimSpace(e.c.KerberosHost)
		return sshclient.ValidateKerberos(e.c.KerberosPrincipal, e.c.KerberosConfig)
	default:
		return errors.New("Choose an SSH authentication method.")
	}
}

func (e *editor) sshSessionMode() el.Element {
	choices := el.Div().Grid(2).Gap(4).P(12)
	for _, mode := range []struct {
		label string
		keep  bool
	}{{"Standard SSH", false}, {"Persistent session", true}} {
		choices.Child(choiceControl(e.c.SSHKeepSession == mode.keep, false).Name(mode.label).H(el.Dp(40)).Rounded(7).Center().CursorPointer().OnClick(func() {
			e.c.SSHKeepSession = mode.keep
			if mode.keep && e.c.SSHSession == "" {
				e.c.SSHSession = "mirage-" + connection.NewID()[:8]
			}
		}).Child(el.Text(mode.label).TextSize(13)))
	}
	section := el.Div().Child(el.Text("Session").TextSize(13).TextColor(colMuted).Px(16).Pt(12), choices)
	if e.c.SSHKeepSession {
		behavior := el.Div().Grid(2).Gap(4).P(12)
		for _, option := range []struct {
			label string
			fresh bool
		}{{"Resume same session", false}, {"New independent session", true}} {
			behavior.Child(choiceControl(e.c.SSHNewSession == option.fresh, false).Name(option.label).H(el.Dp(44)).Rounded(7).Center().CursorPointer().OnClick(func() { e.c.SSHNewSession = option.fresh }).Child(el.Text(option.label).TextSize(12)))
		}
		section.Child(el.Text("When opening from saved connections").TextSize(12).TextColor(colMuted).Px(16), behavior)
		if e.c.SSHNewSession {
			section.Child(el.Text("Each new tab gets its own persistent session. Reconnect keeps that tab's session. The most recent session name is saved below; choose Resume same session to return to it later.").TextSize(12).TextColor(colMuted).Px(16).Pb(8))
		}
	}
	return section
}
