package ui

import (
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
	"github.com/dyike/mirage/pkg/protocol/tunnel"
)

const (
	testWGPrivate = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	testWGPublic  = "xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg="
	testWGPSK     = "FpCyhws9cxwWoV4xELtfJvjJN+zQVRPISllRWgeopVE="
)

const testSurge = `[Proxy]
WG-Home-CU = wireguard, section-name=A
WG-Home-CT = wireguard, section-name=B

[WireGuard A]
private-key = ` + testWGPrivate + `
self-ip = 192.168.11.6
peer = (public-key = ` + testWGPublic + `, allowed-ips = "192.168.5.0/24", endpoint = home.example:51822, preshared-key = ` + testWGPSK + `, keepalive = 25)

[WireGuard B]
private-key = ` + testWGPrivate + `
self-ip = 10.66.66.2
peer = (public-key = ` + testWGPublic + `, allowed-ips = "192.168.5.0/24", endpoint = home.example:51821)
`

func TestTunnelImportKeepsKeysInVault(t *testing.T) {
	dir := t.TempDir()
	vault := memoryVault{}
	a := New(Options{}, store.OpenAt(dir), vault)
	a.openSettings()
	ti := newTunnelImport(a, testSurge)
	a.tunnelImport = ti
	ti.save()
	if ti.err != "" || a.tunnelImport != nil {
		t.Fatalf("import failed: %q", ti.err)
	}
	tunnels := a.store.Tunnels()
	if len(tunnels) != 2 || tunnels[0].Name != "WG-Home-CU" || tunnels[1].Name != "WG-Home-CT" {
		t.Fatalf("imported %+v", tunnels)
	}
	if got := a.store.Preferences().DefaultTunnel; got != tunnels[0].ID || a.settings.prefs.DefaultTunnel != got {
		t.Fatalf("default %q, want the first import", got)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "tunnels.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), testWGPrivate) || strings.Contains(string(raw), testWGPSK) {
		t.Fatal("tunnels.json holds a key")
	}
	var secrets tunnel.Secrets
	if err := json.Unmarshal([]byte(vault[tunnelSecretPrefix+tunnels[0].ID]), &secrets); err != nil || secrets.PrivateKey != testWGPrivate || secrets.PresharedKeys[0] != testWGPSK {
		t.Fatalf("vault holds %+v, %v", secrets, err)
	}

	if err := a.deleteTunnel(tunnels[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := vault[tunnelSecretPrefix+tunnels[0].ID]; ok {
		t.Fatal("deleting left the keys in the vault")
	}
	if a.store.Preferences().DefaultTunnel != "" {
		t.Fatal("deleting the default left it the default")
	}
}

func TestTunnelImportRejectsBadText(t *testing.T) {
	a := New(Options{}, store.OpenAt(t.TempDir()), memoryVault{})
	ti := newTunnelImport(a, "not a configuration")
	a.tunnelImport = ti
	ti.save()
	if ti.err == "" || a.tunnelImport == nil || len(a.store.Tunnels()) != 0 {
		t.Fatal("bad text was imported")
	}
}

// Addresses come from a documentation range, which no test machine's own
// network contains.
func TestTunnelForChoosesByConnection(t *testing.T) {
	a := New(Options{}, store.OpenAt(t.TempDir()), memoryVault{})
	cfg, err := a.saveTunnel(tunnel.Config{
		Name: "Home", PrivateKey: testWGPrivate,
		Addresses: []netip.Prefix{netip.MustParsePrefix("192.168.11.6/32")},
		Peers:     []tunnel.Peer{{PublicKey: testWGPublic, Endpoint: "home.example:51822", AllowedIPs: []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	use := func(c connection.Profile) bool {
		t.Helper()
		_, ok, err := a.tunnelFor(c)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	routed := connection.Profile{Host: "198.51.100.7"}
	if use(routed) {
		t.Fatal("tunnel used with no default")
	}
	prefs := a.store.Preferences()
	prefs.DefaultTunnel = cfg.ID
	a.store.SetPreferences(prefs)
	if !use(routed) || !use(connection.Profile{Host: "198.51.100.7:5900"}) || !use(connection.Profile{Host: "studio.home.example"}) {
		t.Fatal("the default skipped a host it routes")
	}
	if use(connection.Profile{Host: "10.1.2.3"}) || use(connection.Profile{Host: "studio.local"}) || use(connection.Profile{Host: "127.0.0.1"}) {
		t.Fatal("the default took a host it doesn't route, a Bonjour name or this machine")
	}
	if use(connection.Profile{Host: "198.51.100.7", Tunnel: connection.TunnelDirect}) {
		t.Fatal("Direct used the tunnel")
	}
	if !use(connection.Profile{Host: "10.1.2.3", Tunnel: cfg.ID}) {
		t.Fatal("an explicit choice depends on routes")
	}
	if _, _, err := a.tunnelFor(connection.Profile{Host: "10.1.2.3", Tunnel: "gone"}); !errors.Is(err, errTunnelMissing) {
		t.Fatalf("deleted configuration: %v", err)
	}
}

func TestTunnelNeedsVault(t *testing.T) {
	a := New(Options{}, store.OpenAt(t.TempDir()), nil)
	if _, err := a.saveTunnel(tunnel.Config{Name: "Home"}); err == nil {
		t.Fatal("saved keys without a vault")
	}
}

func TestHomeSwitchesDefaultTunnel(t *testing.T) {
	a := testApp(t)
	h := &appHarness{root: el.Root(a)}
	h.frame()
	if _, ok := a.store.Tunnel(a.store.Preferences().DefaultTunnel); ok || a.lib.tunnelMenu {
		t.Fatal("unexpected tunnel state")
	}
	ti := newTunnelImport(a, testSurge)
	ti.save()
	h.frame()
	tunnels := a.store.Tunnels()
	h.click(t, "WireGuard: WG-Home-CU", semantic.Button)
	if !a.lib.tunnelMenu {
		t.Fatal("the switch didn't open its menu")
	}
	h.click(t, "Use WG-Home-CT", semantic.Button)
	if got := a.store.Preferences().DefaultTunnel; got != tunnels[1].ID || a.lib.tunnelMenu {
		t.Fatalf("default %q after choosing WG-Home-CT", got)
	}
	h.click(t, "WireGuard: WG-Home-CT", semantic.Button)
	h.click(t, "Use Direct", semantic.Button)
	if got := a.store.Preferences().DefaultTunnel; got != "" {
		t.Fatalf("default %q after choosing Direct", got)
	}
	h.click(t, "WireGuard: Direct", semantic.Button)
	h.click(t, "Manage WireGuard", semantic.Button)
	if a.settings == nil {
		t.Fatal("Manage didn't open Settings")
	}
}
