package rdp

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"net"
)

// CertificateError means a leaf certificate needs explicit user trust.
// Expected is empty on first use; otherwise the saved pin no longer matches.
type CertificateError struct{ Expected, Fingerprint string }

func (e *CertificateError) Error() string {
	if e.Expected == "" {
		return "rdp: server certificate is not trusted"
	}
	return "rdp: server certificate has changed"
}

func upgradeTLS(ctx context.Context, conn net.Conn, serverName string, cfg Config) (*tls.Conn, error) {
	return upgradeTLSBound(ctx, conn, serverName, cfg, 0)
}

func upgradeTLSBound(ctx context.Context, conn net.Conn, serverName string, cfg Config, maxTLS uint16) (*tls.Conn, error) {
	if maxTLS != 0 && maxTLS != tls.VersionTLS12 && maxTLS != tls.VersionTLS13 {
		return nil, errors.New("rdp: TLS probe bound must be TLS 1.2 or 1.3")
	}
	var pin []byte
	if cfg.CertFingerprint != "" {
		var err error
		pin, err = hex.DecodeString(cfg.CertFingerprint)
		if err != nil || len(pin) != sha256.Size {
			return nil, errors.New("rdp: saved certificate fingerprint is not SHA-256")
		}
	}
	client := tls.Client(conn, &tls.Config{
		MinVersion: tls.VersionTLS12,
		MaxVersion: maxTLS,
		ServerName: serverName,
		// RDP servers commonly use self-signed certificates. Trust is
		// explicitly checked by the pin/TOFU callback, never silently skipped.
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if len(state.PeerCertificates) == 0 {
				return errors.New("rdp: server did not provide a certificate")
			}
			fingerprint := sha256.Sum256(state.PeerCertificates[0].Raw)
			if len(pin) != 0 && subtle.ConstantTimeCompare(pin, fingerprint[:]) == 1 {
				return nil
			}
			encoded := hex.EncodeToString(fingerprint[:])
			if cfg.OnCertificate != nil && cfg.OnCertificate(ctx, encoded) {
				return ctx.Err()
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			return &CertificateError{Expected: cfg.CertFingerprint, Fingerprint: encoded}
		},
	})
	if err := client.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	return client, nil
}
