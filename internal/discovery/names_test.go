package discovery

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func desktopTestCertificate(t *testing.T, commonName string, dnsNames []string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: commonName}, DNSNames: dnsNames,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestRDPCertificateNamesDoNotEstablishTrust(t *testing.T) {
	for _, test := range []struct {
		common string
		san    []string
		want   string
	}{
		{"DESKTOP-7SD1V0Q", nil, "DESKTOP-7SD1V0Q"},
		{"xrdp", []string{"linux-pc.local"}, "linux-pc.local"},
		{"Linux-PC", []string{"*.example.com"}, "Linux-PC"},
		{"localhost", nil, ""},
		{"192.168.5.242", nil, ""},
		{"bad\nname", nil, ""},
	} {
		t.Run(test.common, func(t *testing.T) {
			certificate := desktopTestCertificate(t, test.common, test.san)
			client, peer := net.Pipe()
			t.Cleanup(func() { client.Close(); peer.Close() })
			client.SetDeadline(time.Now().Add(time.Second))
			peer.SetDeadline(time.Now().Add(time.Second))
			done := make(chan error, 1)
			go func() {
				server := tls.Server(peer, &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12})
				done <- server.Handshake()
			}()
			if name := rdpCertificateName(context.Background(), client); name != test.want {
				t.Fatalf("certificate label=%q, want %q", name, test.want)
			}
			if err := <-done; err == nil {
				t.Fatal("discovery established a trusted TLS session")
			}
		})
	}
	t.Run("TLS unavailable keeps service", func(t *testing.T) {
		// A peer rejecting TLS must still be reported as an RDP service.
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		done := make(chan struct{})
		go func() {
			defer close(done)
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(time.Second))
			var request [19]byte
			if _, err := io.ReadFull(conn, request[:]); err != nil {
				return
			}
			conn.Write([]byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0, 0, 0, 2, 0, 8, 0, 2, 0, 0, 0})
		}()
		valid, name, err := probeDesktop(context.Background(), listener.Addr().String(), "rdp")
		if !valid || name != "" || err != nil {
			t.Fatalf("RDP lost after TLS failure: %v %q %v", valid, name, err)
		}
		<-done
	})
}

func TestReverseNamesPreserveMetadataAndDeduplicateAddresses(t *testing.T) {
	found := []Service{
		{Name: "192.168.5.150", Host: "192.168.5.150:3389"},
		{Name: "192.168.5.150", Host: "192.168.5.150:5901"},
		{Name: "Bonjour Name", Host: "192.168.5.151:5900"},
		{Name: "CERTIFICATE-PC", Host: "192.168.5.152:3389"},
		{Name: "192.168.5.153", Host: "192.168.5.153:3389"},
	}
	var calls atomic.Int32
	resolveComputerNames(context.Background(), found, func(_ context.Context, address string) ([]string, error) {
		calls.Add(1)
		if address == "192.168.5.150" {
			return []string{"localhost", "linux-pc.local."}, nil
		}
		return nil, errors.New("no PTR record")
	})
	want := []string{"linux-pc.local", "linux-pc.local", "Bonjour Name", "CERTIFICATE-PC", "192.168.5.153"}
	for i, service := range found {
		if service.Name != want[i] {
			t.Fatalf("name[%d]=%q, want %q", i, service.Name, want[i])
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("reverse lookups were not limited to unnamed, unique hosts: %d", calls.Load())
	}
}

func TestReverseNameCancellationKeepsDiscoveredService(t *testing.T) {
	found := []Service{{Name: "192.168.5.150", Host: "192.168.5.150:3389"}}
	ctx, cancel := context.WithCancel(context.Background())
	resolveComputerNames(ctx, found, func(ctx context.Context, _ string) ([]string, error) {
		cancel()
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if found[0].Name != "192.168.5.150" {
		t.Fatal("canceled lookup changed the discovered service")
	}
}
