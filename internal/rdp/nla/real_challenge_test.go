package nla

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
	"time"
)

// This opt-in interoperability probe sends only the public negotiation
// token. No username, password, NTLM response or delegated credentials are
// sent, so it cannot validate authentication or desktop functionality.
func TestRealServerChallenge(t *testing.T) {
	if os.Getenv("MIRAGE_RDP_TEST_CHALLENGE") != "1" {
		t.Skip("set MIRAGE_RDP_TEST_CHALLENGE=1, MIRAGE_RDP_TEST_HOST and MIRAGE_RDP_TEST_CERT")
	}
	address := os.Getenv("MIRAGE_RDP_TEST_HOST")
	pin, err := hex.DecodeString(os.Getenv("MIRAGE_RDP_TEST_CERT"))
	if address == "" || err != nil || len(pin) != 32 {
		t.Fatal("explicit host:port and trusted SHA-256 pin required")
	}
	for _, version := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		t.Run(fmt.Sprintf("TLS%04x", version), func(t *testing.T) {
			conn, err := net.DialTimeout("tcp", address, 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(5 * time.Second))
			// Fixed X.224 request from MS-RDPBCGR: SSL | HYBRID.
			if _, err := conn.Write(unhex(t, "030000130ee000000000000100080003000000")); err != nil {
				t.Fatal(err)
			}
			var response [19]byte
			if _, err := io.ReadFull(conn, response[:]); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(response[:4], []byte{3, 0, 0, 19}) || response[11] != 2 || binary.LittleEndian.Uint32(response[15:]) != 2 {
				t.Fatal("server did not select HYBRID")
			}
			client := tls.Client(conn, &tls.Config{
				MinVersion: version, MaxVersion: version,
				InsecureSkipVerify: true, // Explicit pin below; never delegate credentials.
				VerifyConnection: func(state tls.ConnectionState) error {
					if len(state.PeerCertificates) == 0 {
						return fmt.Errorf("no server certificate")
					}
					got := sha256.Sum256(state.PeerCertificates[0].Raw)
					if subtle.ConstantTimeCompare(pin, got[:]) != 1 {
						return fmt.Errorf("certificate pin mismatch")
					}
					return nil
				},
			})
			if err := client.Handshake(); err != nil {
				t.Fatal("TLS handshake:", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			credsspVersion, err := ProbeChallenge(ctx, client)
			if err != nil {
				t.Fatal("challenge:", err)
			}
			t.Logf("CredSSP version=%d, NTLM challenge received; no credentials sent", credsspVersion)
		})
	}
}
