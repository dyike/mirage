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
