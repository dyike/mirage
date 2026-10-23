package rdp

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestServerAddress(t *testing.T) {
	for _, tc := range []struct{ input, host, endpoint string }{
		{"desktop.local", "desktop.local", "desktop.local:3389"},
		{"192.0.2.1", "192.0.2.1", "192.0.2.1:3389"},
		{"desktop.local:3390", "desktop.local", "desktop.local:3390"},
		{"[2001:db8::1]:3390", "2001:db8::1", "[2001:db8::1]:3390"},
		{"2001:db8::1", "2001:db8::1", "[2001:db8::1]:3389"},
		{"[2001:db8::1]", "2001:db8::1", "[2001:db8::1]:3389"},
		{"fe80::1%en0", "fe80::1%en0", "[fe80::1%en0]:3389"},
	} {
		host, endpoint, err := serverAddress(tc.input)
		if err != nil || host != tc.host || endpoint != tc.endpoint {
			t.Fatalf("address %q = %q %q %v", tc.input, host, endpoint, err)
		}
	}
	for _, input := range []string{"", " desktop.local", "desktop.local\n", "https://desktop.local", "desktop.local:", ":3389", "desktop.local:3389:2", "[::1", "desktop.local\x00"} {
		if _, _, err := serverAddress(input); err == nil {
			t.Fatalf("accepted invalid server address %q", input)
		}
	}
}

func TestTransportCanceledBeforeDial(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := dialTransport(ctx, "127.0.0.1:3389", Config{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled dial = %v", err)
	}
}

// This test requires a real xrdp/Windows endpoint. It deliberately tests
// only the transport/security stage; it is not desktop or GFX acceptance.
func TestRealServerSecurityTransport(t *testing.T) {
	address := os.Getenv("MIRAGE_RDP_TEST_HOST")
	if address == "" {
		t.Skip("set MIRAGE_RDP_TEST_HOST and MIRAGE_RDP_TEST_CERT for a real server")
	}
	if os.Getenv("MIRAGE_RDP_TEST_CERT") == "" {
		t.Fatal("a trusted SHA-256 certificate pin is required for integration testing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	transport, err := dialTransport(ctx, address, Config{CertFingerprint: os.Getenv("MIRAGE_RDP_TEST_CERT"),
		Username: os.Getenv("MIRAGE_RDP_TEST_USER"), Domain: os.Getenv("MIRAGE_RDP_TEST_DOMAIN"), Password: os.Getenv("MIRAGE_RDP_TEST_PASS")})
	if err != nil {
		t.Fatal(err)
	}
	defer transport.conn.NetConn().Close()
	if !transport.conn.ConnectionState().HandshakeComplete {
		t.Fatal("TLS handshake was not completed")
	}
	t.Logf("security protocol=%d TLS=%#x", transport.negotiation.protocol, transport.conn.ConnectionState().Version)
}
