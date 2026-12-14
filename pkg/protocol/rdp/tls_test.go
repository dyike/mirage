package rdp

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

func TestRDPTransportUsesTLS12WithTLS13CapablePeer(t *testing.T) {
	cert := tlsTestCertificate(t)
	fingerprint := sha256.Sum256(cert.Certificate[0])
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		var request [19]byte
		if _, err := io.ReadFull(conn, request[:]); err != nil {
			done <- err
			return
		}
		_, err = conn.Write(unhex("030000130ed000000000000200080001000000"))
		if err == nil {
			peer := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS13})
			err = peer.Handshake()
		}
		done <- err
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tr, err := dialTransport(ctx, listener.Addr().String(), Config{CertFingerprint: hex.EncodeToString(fingerprint[:])})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.conn.NetConn().Close()
	if tr.conn.ConnectionState().Version != tls.VersionTLS12 {
		t.Fatal("normal RDP transport negotiated the incompatible TLS 1.3 path")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func tlsTestCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: []string{"rdp.test"}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func tlsTestConnection(t *testing.T, cert tls.Certificate, maxVersion uint16) net.Conn {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		peer, err := listener.Accept()
		if err != nil {
			return
		}
		defer peer.Close()
		peer.SetDeadline(time.Now().Add(3 * time.Second))
		server := tls.Server(peer, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS10, MaxVersion: maxVersion})
		server.Handshake()
	}()
	conn, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		listener.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Close()
		listener.Close()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			t.Error("TLS peer did not exit")
		}
	})
	return conn
}

func TestTLSCertificateTrust(t *testing.T) {
	cert := tlsTestCertificate(t)
	fp := sha256.Sum256(cert.Certificate[0])
	fingerprint := hex.EncodeToString(fp[:])
	for _, tc := range []struct {
		name, pin string
		prompt    bool
		accept    bool
		wantError bool
	}{
		{"first rejected", "", true, false, true},
		{"first accepted", "", true, true, false},
		{"known certificate", fingerprint, false, false, false},
		{"uppercase saved pin", strings.ToUpper(fingerprint), false, false, false},
		{"changed rejected", strings.Repeat("00", 32), true, false, true},
		{"changed accepted", strings.Repeat("00", 32), true, true, false},
		{"no trust callback", "", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{CertFingerprint: tc.pin}
			called := 0
			if tc.prompt {
				cfg.OnCertificate = func(_ context.Context, actual string) bool {
					called++
					if actual != fingerprint {
						t.Errorf("fingerprint = %s, want %s", actual, fingerprint)
					}
					return tc.accept
				}
			}
			conn := tlsTestConnection(t, cert, tls.VersionTLS13)
			client, err := upgradeTLS(context.Background(), conn, "rdp.test", cfg)
			if tc.wantError {
				var certErr *CertificateError
				if !errors.As(err, &certErr) || certErr.Expected != tc.pin || certErr.Fingerprint != fingerprint || client != nil {
					t.Fatalf("certificate trust error = %v", err)
				}
			} else if err != nil || client == nil || client.ConnectionState().Version < tls.VersionTLS12 {
				t.Fatalf("trusted TLS connection: %v", err)
			}
			if (called == 1) != tc.prompt {
				t.Fatalf("trust prompt count = %d", called)
			}
		})
	}
}

func TestTLSRejectsMalformedPinAndOldTLS(t *testing.T) {
	cert := tlsTestCertificate(t)
	for _, pin := range []string{"xyz", "00", strings.Repeat("zz", 32)} {
		if _, err := upgradeTLS(context.Background(), tlsTestConnection(t, cert, tls.VersionTLS13), "rdp.test", Config{CertFingerprint: pin}); err == nil {
			t.Fatalf("accepted malformed pin %q", pin)
		}
	}
	if _, err := upgradeTLS(context.Background(), tlsTestConnection(t, cert, tls.VersionTLS11), "rdp.test", Config{
		OnCertificate: func(context.Context, string) bool { return true },
	}); err == nil {
		t.Fatal("accepted TLS older than 1.2")
	}
}

func TestTLSCertificatePromptCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := tlsTestConnection(t, tlsTestCertificate(t), tls.VersionTLS13)
	_, err := upgradeTLS(ctx, conn, "rdp.test", Config{OnCertificate: func(promptCtx context.Context, _ string) bool {
		cancel()
		<-promptCtx.Done()
		return false
	}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("certificate prompt cancellation = %v", err)
	}
}
