package rdp

import (
	"context"
	"crypto/tls"
	"errors"
)

type SecurityProbeResult struct {
	TLSVersion, Cipher uint16
	CredSSPVersion     int
}

// ProbeSecurity verifies the pin, TLS and public CredSSP challenge without
// any credentials. A nonzero maxTLS bounds this diagnostic connection only.
func ProbeSecurity(ctx context.Context, address, pin string, maxTLS uint16) (result SecurityProbeResult, err error) {
	if pin == "" {
		return result, errors.New("rdp: security probe requires a trusted certificate pin")
	}
	if maxTLS != 0 && maxTLS != tls.VersionTLS12 && maxTLS != tls.VersionTLS13 {
		return result, errors.New("rdp: security probe requires TLS 1.2 or 1.3")
	}
	tr, err := dialSecurity(ctx, address, Config{CertFingerprint: pin, ConnectionDiagnostics: true}, maxTLS, &result.CredSSPVersion)
	if err != nil {
		return result, err
	}
	defer tr.conn.NetConn().Close()
	state := tr.conn.ConnectionState()
	result.TLSVersion, result.Cipher = state.Version, state.CipherSuite
	return result, err
}
