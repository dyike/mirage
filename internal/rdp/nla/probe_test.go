package nla

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"testing"
)

func TestChallengeProbeNeverSendsCredentials(t *testing.T) {
	cert := nlaTestCertificate(t)
	client, done := nlaTestPair(t, cert, func(conn *tls.Conn) error {
		request, err := readRequest(conn)
		if err != nil || len(request.NegoTokens) != 1 || len(request.AuthInfo) != 0 || len(request.PubKeyAuth) != 0 || len(request.ClientNonce) != 0 {
			return errRequest
		}
		if err := writeRequest(conn, tsRequest{Version: 6, NegoTokens: []negoToken{{spnegoResponse(microsoftChallenge(t))}}}); err != nil {
			return err
		}
		var b [1]byte
		n, err := conn.Read(b[:])
		if n != 0 || !errors.Is(err, io.EOF) {
			return errRequest // No authenticate or credential message allowed.
		}
		return nil
	})
	version, err := ProbeChallenge(context.Background(), client)
	client.NetConn().Close()
	if err != nil || version != 6 {
		t.Fatal(version, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
