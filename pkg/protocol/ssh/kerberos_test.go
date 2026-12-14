package ssh

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

const kerberosTestConfig = `[libdefaults]
 default_realm = EXAMPLE.COM
 dns_lookup_kdc = true
 udp_preference_limit = 1465
[realms]
 EXAMPLE.COM = {
  kdc = kdc.example.com:88
 }
[domain_realm]
 .example.com = EXAMPLE.COM
`

func TestKerberosConfiguration(t *testing.T) {
	for _, principal := range []string{"alice", "alice@EXAMPLE.COM"} {
		cfg, user, realm, err := parseKerberos(principal, kerberosTestConfig)
		if err != nil || user != "alice" || realm != "EXAMPLE.COM" || cfg.DomainRealm[".example.com"] != "EXAMPLE.COM" {
			t.Fatalf("parse: %v %s %s", err, user, realm)
		}
	}
	for _, tc := range []struct{ principal, text string }{
		{"", kerberosTestConfig}, {"alice@OTHER.COM", kerberosTestConfig}, {"alice", ""},
		{"alice", "include /etc/krb5.conf\n" + kerberosTestConfig},
		{"alice", strings.Repeat("#", (64<<10)+1)},
	} {
		if ValidateKerberos(tc.principal, tc.text) == nil {
			t.Fatal("accepted invalid Kerberos configuration")
		}
	}
}

type kerberosDialer struct{ called chan string }

func (d kerberosDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	select {
	case d.called <- network + " " + address:
	default:
	}
	local, remote := net.Pipe()
	go func() { <-ctx.Done(); remote.Close() }()
	return local, nil
}
func TestKerberosUsesConnectionDialerAndCancels(t *testing.T) {
	d := kerberosDialer{make(chan string, 4)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, cleanup, err := newKerberos(ctx, Config{KerberosPrincipal: "alice", KerberosConfig: kerberosTestConfig, Password: "secret", Dialer: d})
		if cleanup != nil {
			cleanup()
		}
		done <- err
	}()
	select {
	case address := <-d.called:
		if address != "tcp kdc.example.com:88" {
			t.Fatalf("KDC route: %s", address)
		}
	case err := <-done:
		t.Fatalf("ticket acquisition returned before dialing KDC: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("KDC request bypassed configured dialer")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled login succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("canceled Kerberos login remained blocked")
	}
}

func TestKDCProxyRelaysTCP(t *testing.T) {
	remote, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer remote.Close()
	go func() {
		c, err := remote.Accept()
		if err == nil {
			defer c.Close()
			io.Copy(c, c)
		}
	}()
	local, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { serveKDCProxy(ctx, local, &net.Dialer{}, remote.Addr().String()); close(done) }()
	c, err := net.Dial("tcp", local.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	packet := []byte{0, 0, 0, 3, 1, 2, 3}
	if _, err = c.Write(packet); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(packet))
	if _, err = io.ReadFull(c, got); err != nil || string(got) != string(packet) {
		t.Fatalf("proxy response %v: %v", got, err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("proxy did not close active connections")
	}
}
