package ui

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strings"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/tunnel"
)

// WireGuard keys are kept in the vault under this prefix and the
// configuration's ID, apart from connection passwords (stored by the
// connection's ID).
const tunnelSecretPrefix = "wireguard-"

var errTunnelMissing = errors.New("this connection's WireGuard configuration no longer exists; choose another in Edit Connection")

// tunnelFor picks the WireGuard configuration c connects through, if any.
// A connection's own choice always applies. The default applies only to a
// host the tunnel routes that is not on a network this device is attached
// to, so the same connection works at home and away.
func (a *App) tunnelFor(c connection.Profile) (cfg tunnel.Config, ok bool, err error) {
	switch c.Tunnel {
	case connection.TunnelDirect:
		return tunnel.Config{}, false, nil
	case "":
		id := a.store.Preferences().DefaultTunnel
		if id == "" {
			return tunnel.Config{}, false, nil
		}
		cfg, ok := a.store.Tunnel(id)
		if !ok || !defaultRoutes(cfg, c.Host) {
			return tunnel.Config{}, false, nil
		}
		return cfg, true, nil
	}
	cfg, ok = a.store.Tunnel(c.Tunnel)
	if !ok {
		return tunnel.Config{}, false, errTunnelMissing
	}
	return cfg, true, nil
}

// defaultRoutes decides for the default tunnel: an address it routes and
// that is not on a local network, or a name other than a Bonjour one
// (.local names exist only on the local network).
func defaultRoutes(cfg tunnel.Config, host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return !strings.HasSuffix(strings.ToLower(strings.TrimSuffix(host, ".")), ".local")
	}
	return cfg.Routes(addr) && !tunnel.OnLocalNetwork(addr)
}

// acquireTunnel loads cfg's keys and returns its running tunnel. It blocks
// on the vault and the endpoint's name lookup: call it off the UI thread.
func (a *App) acquireTunnel(ctx context.Context, cfg tunnel.Config) (*tunnel.Tunnel, func(), error) {
	if a.vault == nil {
		return nil, nil, errors.New("WireGuard needs secure key storage, which isn't available on this device")
	}
	raw, err := a.vault.Get(tunnelSecretPrefix + cfg.ID)
	if err != nil {
		return nil, nil, errors.New("couldn't read the keys of WireGuard " + cfg.Name + ": " + err.Error())
	}
	var secrets tunnel.Secrets
	if err := json.Unmarshal([]byte(raw), &secrets); err != nil {
		return nil, nil, errors.New("the keys of WireGuard " + cfg.Name + " are damaged; import it again")
	}
	t, release, err := a.tunnels.Acquire(ctx, cfg.WithSecrets(secrets))
	if err != nil {
		return nil, nil, errors.New("WireGuard " + cfg.Name + ": " + err.Error())
	}
	return t, release, nil
}

// saveTunnel keeps cfg's keys in the vault and the rest in the store.
func (a *App) saveTunnel(cfg tunnel.Config) (tunnel.Config, error) {
	if a.vault == nil {
		return tunnel.Config{}, errors.New("WireGuard needs secure key storage, which isn't available on this device")
	}
	if cfg.ID == "" {
		cfg.ID = connection.NewID()
	}
	secrets, err := json.Marshal(cfg.Secrets())
	if err != nil {
		return tunnel.Config{}, err
	}
	if err := a.vault.Set(tunnelSecretPrefix+cfg.ID, string(secrets)); err != nil {
		return tunnel.Config{}, err
	}
	saved, err := a.store.PutTunnel(cfg)
	if err != nil {
		a.vault.Delete(tunnelSecretPrefix + cfg.ID)
		return tunnel.Config{}, err
	}
	return saved, nil
}

func (a *App) deleteTunnel(id string) error {
	if a.vault != nil {
		if err := a.vault.Delete(tunnelSecretPrefix + id); err != nil {
			return err
		}
	}
	return a.store.DeleteTunnel(id)
}

// tunnelSummary is a configuration's address and endpoint, for lists.
func tunnelSummary(cfg tunnel.Config) string {
	var parts []string
	if len(cfg.Addresses) > 0 {
		parts = append(parts, cfg.Addresses[0].Addr().String())
	}
	if len(cfg.Peers) > 0 {
		parts = append(parts, cfg.Peers[0].Endpoint)
	}
	return strings.Join(parts, " · ")
}

// tunnelName names an imported configuration that has no name of its own
// after its endpoint's host.
func tunnelName(cfg tunnel.Config) string {
	if cfg.Name != "" {
		return cfg.Name
	}
	if len(cfg.Peers) > 0 {
		if host, _, err := net.SplitHostPort(cfg.Peers[0].Endpoint); err == nil {
			return host
		}
	}
	return "WireGuard"
}
