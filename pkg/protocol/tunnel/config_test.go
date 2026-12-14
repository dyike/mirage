package tunnel

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
)

const (
	testPrivate = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	testPublic  = "xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg="
	testPSK     = "FpCyhws9cxwWoV4xELtfJvjJN+zQVRPISllRWgeopVE="
	testPublic2 = "TrMvSoP4jYQlY6RIzBgbssQqY3vxI2Pi+y71lOWWXX0="
)

func TestParseQuick(t *testing.T) {
	text := `# exported by a router
[Interface]
PrivateKey = ` + testPrivate + `
Address = 192.168.11.2/32, fd00::2/128
DNS = 192.168.5.1, home.lan
MTU = 1380

[Peer]
PublicKey = ` + testPublic + `
PresharedKey = ` + testPSK + `
AllowedIPs = 192.168.5.0/24, 192.168.4.1/24
Endpoint = cike.com:51822
PersistentKeepalive = 25
`
	got, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("%d configurations", len(got))
	}
	c := got[0]
	if c.PrivateKey != testPrivate || c.MTU != 1380 || len(c.Addresses) != 2 || len(c.DNS) != 1 {
		t.Fatalf("interface %+v", c)
	}
	p := c.Peers[0]
	if p.PublicKey != testPublic || p.PresharedKey != testPSK || p.Endpoint != "cike.com:51822" || p.Keepalive != 25 {
		t.Fatalf("peer %+v", p)
	}
	// A host address in AllowedIPs means its network.
	if p.AllowedIPs[1] != netip.MustParsePrefix("192.168.4.0/24") {
		t.Fatalf("allowed IPs %v", p.AllowedIPs)
	}
	if !c.Routes(netip.MustParseAddr("192.168.5.181")) || c.Routes(netip.MustParseAddr("10.0.0.1")) {
		t.Fatal("routes")
	}
}

func TestParseSurge(t *testing.T) {
	text := `[General]
tun-excluded-routes = 192.168.14.0/24

[Proxy]
WG-Home-CU = wireguard, section-name=E2564508, block-quic=off
WG-Home-CT = wireguard, section-name=E2564509, block-quic=off

[Rule]
FINAL,DIRECT

[WireGuard E2564508]
private-key = ` + testPrivate + `
self-ip = 192.168.11.6
mtu = 1420
peer = (public-key = ` + testPublic + `, allowed-ips = "0.0.0.0/0, ::/0", endpoint = cike.com:51822, preshared-key = ` + testPSK + `, keepalive = 25)

[WireGuard E2564509]
private-key =  ` + testPrivate + `
self-ip = 10.66.66.2
mtu = 1420
peer = (public-key = ` + testPublic2 + `, allowed-ips = "0.0.0.0/0, ::/0", endpoint = cike.com:51821, preshared-key =  ` + testPSK + `, keepalive = 25)
`
	got, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d configurations", len(got))
	}
	if got[0].Name != "WG-Home-CU" || got[1].Name != "WG-Home-CT" {
		t.Fatalf("names %q %q", got[0].Name, got[1].Name)
	}
	c := got[1]
	if c.Addresses[0] != netip.MustParsePrefix("10.66.66.2/32") || c.MTU != 1420 {
		t.Fatalf("interface %+v", c)
	}
	p := c.Peers[0]
	if p.PublicKey != testPublic2 || p.PresharedKey != testPSK || p.Endpoint != "cike.com:51821" || p.Keepalive != 25 || len(p.AllowedIPs) != 2 {
		t.Fatalf("peer %+v", p)
	}
}

func TestParseRejects(t *testing.T) {
	for name, text := range map[string]string{
		"empty":       "",
		"no peer":     "[Interface]\nPrivateKey = " + testPrivate + "\nAddress = 10.0.0.2/32\n",
		"bad key":     "[Interface]\nPrivateKey = eE8nq\nAddress = 10.0.0.2/32\n[Peer]\nPublicKey = " + testPublic + "\nEndpoint = a:1\nAllowedIPs = 0.0.0.0/0\n",
		"no endpoint": "[Interface]\nPrivateKey = " + testPrivate + "\nAddress = 10.0.0.2/32\n[Peer]\nPublicKey = " + testPublic + "\nAllowedIPs = 0.0.0.0/0\n",
	} {
		if _, err := Parse(text); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}

// Keys never reach the JSON the store writes; they travel as Secrets.
func TestConfigJSONOmitsSecrets(t *testing.T) {
	got, err := Parse("[Interface]\nPrivateKey = " + testPrivate + "\nAddress = 10.0.0.2/32\n[Peer]\nPublicKey = " + testPublic + "\nPresharedKey = " + testPSK + "\nEndpoint = a:1\nAllowedIPs = 0.0.0.0/0\n")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(got[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), testPrivate) || strings.Contains(string(b), testPSK) {
		t.Fatalf("JSON holds a secret: %s", b)
	}
	var back Config
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	back = back.WithSecrets(got[0].Secrets())
	if back.Fingerprint() != got[0].Fingerprint() {
		t.Fatal("configuration changed through JSON and secrets")
	}
}
