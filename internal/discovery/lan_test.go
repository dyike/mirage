package discovery

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/dyike/mirage/internal/connection"
)

func TestLANHostsExcludeSelfNetworkBroadcastAndDuplicateInterfaces(t *testing.T) {
	hosts := lanHosts([]netip.Prefix{netip.MustParsePrefix("192.168.5.82/24"), netip.MustParsePrefix("192.168.5.83/24")})
	if len(hosts) != 252 {
		t.Fatalf("unexpected LAN target count: %d", len(hosts))
	}
	for _, excluded := range []string{"192.168.5.0", "192.168.5.82", "192.168.5.83", "192.168.5.255"} {
		if slices.Contains(hosts, netip.MustParseAddr(excluded)) {
			t.Fatalf("excluded address became a probe target: %s", excluded)
		}
	}
	if !slices.Contains(hosts, netip.MustParseAddr("192.168.5.149")) {
		t.Fatal("Windows peer missing from LAN targets")
	}
}

func TestLANHostsBoundLargeNetworksAndRespectSmallerSubnets(t *testing.T) {
	hosts := lanHosts([]netip.Prefix{netip.MustParsePrefix("10.20.30.45/8"), netip.MustParsePrefix("203.0.113.1/24"), netip.MustParsePrefix("fd00::1/64")})
	if len(hosts) != 253 {
		t.Fatalf("large/private network was not bounded: %d", len(hosts))
	}
	for _, address := range hosts {
		if !netip.MustParsePrefix("10.20.30.0/24").Contains(address) {
			t.Fatalf("probe escaped local /24: %s", address)
		}
	}
	hosts = lanHosts([]netip.Prefix{netip.MustParsePrefix("192.168.5.82/30"), netip.MustParsePrefix("192.168.6.1/31")})
	if !slices.Equal(hosts, []netip.Addr{netip.MustParseAddr("192.168.5.81")}) {
		t.Fatalf("small subnet targets: %v", hosts)
	}
}

func TestLANHostBudgetBoundsMultipleInterfaces(t *testing.T) {
	var prefixes []netip.Prefix
	for subnet := byte(0); subnet < 6; subnet++ {
		prefixes = append(prefixes, netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 20, subnet, 42}), 24))
	}
	hosts := lanHosts(prefixes)
	if len(hosts) != lanHostLimit {
		t.Fatalf("host budget not enforced: %d", len(hosts))
	}
}

func desktopTestServer(t *testing.T, protocol string, response []byte) (string, <-chan error) {
	t.Helper()
	var certificate *tls.Certificate
	if protocol == connection.ProtocolRDP && len(response) == 19 && response[11] == 2 && (response[15] == 1 || response[15] == 2) {
		cert := desktopTestCertificate(t, "TEST-PC", nil)
		certificate = &cert
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		if protocol == connection.ProtocolRDP {
			request := make([]byte, 19)
			if _, err := io.ReadFull(conn, request); err != nil {
				done <- err
				return
			}
			if !bytes.Equal(request, []byte{3, 0, 0, 19, 14, 0xe0, 0, 0, 0, 0, 0, 1, 0, 8, 0, 3, 0, 0, 0}) {
				done <- errors.New("probe sent unexpected negotiation or user data")
				return
			}
		}
		if _, err := conn.Write(response); err != nil {
			done <- err
			return
		}
		if certificate != nil {
			server := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{*certificate}, MinVersion: tls.VersionTLS12})
			if err := server.Handshake(); err == nil {
				done <- errors.New("discovery completed TLS instead of stopping at the certificate")
				return
			}
			done <- nil
			return
		}
		var extra [1]byte
		n, err := conn.Read(extra[:])
		networkError, isNetworkError := err.(net.Error)
		if n != 0 || err == nil || isNetworkError && networkError.Timeout() {
			done <- errors.New("probe did not stop before authentication")
			return
		}
		done <- nil
	}()
	return listener.Addr().String(), done
}

func TestDesktopProbesRecognizeRDPAndVNCWithoutAuthentication(t *testing.T) {
	for _, test := range []struct {
		name, protocol string
		response       []byte
		valid          bool
	}{
		{"vnc-3.8", connection.ProtocolVNC, []byte("RFB 003.008\n"), true},
		{"vnc-3.3", connection.ProtocolVNC, []byte("RFB 003.003\n"), true},
		{"not-vnc", connection.ProtocolVNC, []byte("HTTP/1.1 200"), false},
		{"bad-version", connection.ProtocolVNC, []byte("RFB abc.def\n"), false},
		{"rdp-nla", connection.ProtocolRDP, []byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0, 0, 0, 2, 0, 8, 0, 2, 0, 0, 0}, true},
		{"rdp-tls", connection.ProtocolRDP, []byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0, 0, 0, 2, 0, 8, 0, 1, 0, 0, 0}, true},
		{"rdp-security-rejection", connection.ProtocolRDP, []byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0, 0, 0, 3, 0, 8, 0, 5, 0, 0, 0}, true},
		{"rdp-legacy", connection.ProtocolRDP, []byte{3, 0, 0, 11, 6, 0xd0, 0, 0, 0, 0, 0}, true},
		{"not-rdp", connection.ProtocolRDP, []byte("HTTP/1.1 200 OK\r\n"), false},
		{"bad-tpkt", connection.ProtocolRDP, []byte{3, 0, 0xff, 0xff}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			host, server := desktopTestServer(t, test.protocol, test.response)
			valid, name, err := probeDesktop(context.Background(), host, test.protocol)
			if err != nil || valid != test.valid {
				t.Fatalf("probe: valid=%v err=%v, want=%v", valid, err, test.valid)
			}
			if test.name == "rdp-nla" || test.name == "rdp-tls" {
				if name != "TEST-PC" {
					t.Fatalf("RDP certificate name missing: %q", name)
				}
			}
			if err := <-server; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLANProbesFindServicesWithoutAdvertisements(t *testing.T) {
	rdp, rdpDone := desktopTestServer(t, connection.ProtocolRDP, []byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0, 0, 0, 2, 0, 8, 0, 2, 0, 0, 0})
	vnc, vncDone := desktopTestServer(t, connection.ProtocolVNC, []byte("RFB 003.008\n"))
	found, err := probeLANHosts(context.Background(), []netip.Addr{netip.MustParseAddr("127.0.0.1")}, []desktopPort{
		{uint16(netip.MustParseAddrPort(rdp).Port()), connection.ProtocolRDP},
		{uint16(netip.MustParseAddrPort(vnc).Port()), connection.ProtocolVNC},
	})
	if err != nil || len(found) != 2 {
		t.Fatalf("LAN discovery: found=%+v err=%v", found, err)
	}
	for _, done := range []<-chan error{rdpDone, vncDone} {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := probeLANHosts(ctx, []netip.Addr{netip.MustParseAddr("127.0.0.1")}, desktopPorts[:]); !errors.Is(err, context.Canceled) {
		t.Fatalf("LAN scan ignored cancellation: %v", err)
	}
}

func TestDiscoverySourcesPreferAdvertisementsAndKeepPartialSuccess(t *testing.T) {
	probe := Service{Name: "192.168.5.149", Host: "192.168.5.149:3389", Proto: connection.ProtocolRDP}
	advertised := probe
	advertised.Name = "Work PC"
	source := func(services []Service, err error) func(context.Context) ([]Service, error) {
		return func(context.Context) ([]Service, error) { return services, err }
	}
	failed := errors.New("mDNS unavailable")
	found, err := browseSources(context.Background(), source([]Service{probe}, nil), source([]Service{advertised}, nil))
	if err != nil || len(found) != 1 || found[0].Name != "Work PC" {
		t.Fatalf("advertised metadata lost: found=%+v err=%v", found, err)
	}
	found, err = browseSources(context.Background(), source([]Service{probe}, nil), source(nil, failed))
	if err != nil || len(found) != 1 {
		t.Fatalf("one failed source discarded working discovery: found=%+v err=%v", found, err)
	}
	if _, err := browseSources(context.Background(), source(nil, failed)); !errors.Is(err, failed) {
		t.Fatalf("empty failed scan hid its error: %v", err)
	}
}

func TestLocalDiscoveryIntegration(t *testing.T) {
	if os.Getenv("MIRAGE_TEST_DISCOVERY") != "1" {
		t.Skip("set MIRAGE_TEST_DISCOVERY=1 to browse and probe the attached LAN")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	found, err := Browse(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, service := range found {
		t.Logf("%s %s %s", service.Proto, service.Name, service.Host)
	}
	t.Logf("found %d remote desktop services", len(found))
}
