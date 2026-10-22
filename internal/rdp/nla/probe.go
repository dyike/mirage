package nla

import (
	"context"
	"crypto/tls"
)

// ProbeChallenge sends only a public NTLM negotiation token over the
// caller's verified TLS connection. It never sends an account or password.
func ProbeChallenge(ctx context.Context, conn *tls.Conn) (version int, err error) {
	err = authenticateConnection(ctx, conn, Credentials{}, &version)
	return
}
