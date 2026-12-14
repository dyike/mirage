package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/tunnel"
)

// WireGuard configurations live in tunnels.json, without their keys: the
// caller keeps those in the credential vault (tunnel.Config.Secrets).

// Tunnels returns the WireGuard configurations in the order they were added.
func (s *Store) Tunnels() []tunnel.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.tunnels)
}

func (s *Store) Tunnel(id string) (tunnel.Config, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tunnels {
		if t.ID == id {
			return t, true
		}
	}
	return tunnel.Config{}, false
}

// PutTunnel adds or replaces a configuration, giving a new one an ID.
func (s *Store) PutTunnel(t tunnel.Config) (tunnel.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.ID == "" {
		t.ID = connection.NewID()
	}
	next := slices.Clone(s.tunnels)
	if i := slices.IndexFunc(next, func(o tunnel.Config) bool { return o.ID == t.ID }); i >= 0 {
		next[i] = t
	} else {
		next = append(next, t)
	}
	if err := s.saveTunnelsLocked(next); err != nil {
		return tunnel.Config{}, err
	}
	return t, nil
}

// DeleteTunnel removes a configuration, and makes the default none when it
// was the default.
func (s *Store) DeleteTunnel(id string) error {
	s.mu.Lock()
	next := slices.DeleteFunc(slices.Clone(s.tunnels), func(t tunnel.Config) bool { return t.ID == id })
	err := s.saveTunnelsLocked(next)
	prefs := s.prefs
	s.mu.Unlock()
	if err != nil || prefs.DefaultTunnel != id {
		return err
	}
	prefs.DefaultTunnel = ""
	return s.SetPreferences(prefs)
}

func (s *Store) saveTunnelsLocked(next []tunnel.Config) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, "tunnels.json")
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return err
	}
	s.tunnels = next
	return nil
}
