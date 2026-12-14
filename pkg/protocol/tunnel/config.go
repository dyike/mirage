// Package tunnel runs a WireGuard tunnel inside the process, on a
// user-space TCP/IP stack, so sessions reach a remote network without a
// system VPN. Packets keep their ports end to end: macOS Screen Sharing's
// media stream, which sends to a fixed port, works through a proxy that
// rewrites UDP ports (such as Surge's WireGuard policy) as long as the
// proxy carries the tunnel's own datagrams.
package tunnel

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// Config is one WireGuard interface and its peers. The private and
// preshared keys are secrets: JSON leaves them out (see Secrets).
type Config struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Addresses []netip.Prefix `json:"addresses"`
	DNS       []netip.Addr   `json:"dns,omitempty"`
	MTU       int            `json:"mtu,omitempty"`
	Peers     []Peer         `json:"peers"`

	PrivateKey string `json:"-"` // base64
}

type Peer struct {
	PublicKey  string         `json:"public_key"` // base64
	Endpoint   string         `json:"endpoint"`   // host:port; the host may be a name
	AllowedIPs []netip.Prefix `json:"allowed_ips"`
	Keepalive  int            `json:"keepalive,omitempty"` // seconds

	PresharedKey string `json:"-"` // base64; empty for none
}

// Secrets are a configuration's keys, kept in the platform vault.
type Secrets struct {
	PrivateKey    string   `json:"private_key"`
	PresharedKeys []string `json:"preshared_keys,omitempty"` // by peer index
}

func (c Config) Secrets() Secrets {
	s := Secrets{PrivateKey: c.PrivateKey}
	for _, p := range c.Peers {
		s.PresharedKeys = append(s.PresharedKeys, p.PresharedKey)
	}
	return s
}

// WithSecrets returns c holding the keys in s.
func (c Config) WithSecrets(s Secrets) Config {
	c.PrivateKey = s.PrivateKey
	c.Peers = append([]Peer(nil), c.Peers...)
	for i := range c.Peers {
		if i < len(s.PresharedKeys) {
			c.Peers[i].PresharedKey = s.PresharedKeys[i]
		}
	}
	return c
}

// 1280 is the IPv6 minimum MTU and avoids silent packet blackholes over
// cross-province PPPoE, cellular (4G/5G), and double-encapsulated WAN paths.
const defaultMTU = 1280

func (c Config) mtu() int {
	if c.MTU >= 1280 && c.MTU <= 9000 {
		return c.MTU
	}
	return defaultMTU
}

// Routes reports whether the tunnel carries traffic to addr.
func (c Config) Routes(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	for _, p := range c.Peers {
		for _, n := range p.AllowedIPs {
			if n.Contains(addr) {
				return true
			}
		}
	}
	return false
}

// Fingerprint changes whenever anything the running tunnel depends on
// changes, keys included.
func (c Config) Fingerprint() string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%v\n%v\n%d\n", c.PrivateKey, c.Addresses, c.DNS, c.mtu())
	for _, p := range c.Peers {
		fmt.Fprintf(h, "%s %s %s %v %d\n", p.PublicKey, p.PresharedKey, p.Endpoint, p.AllowedIPs, p.Keepalive)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Validate checks that c can bring a tunnel up.
func (c Config) Validate() error {
	if _, err := key(c.PrivateKey); err != nil {
		return fmt.Errorf("private key: %w", err)
	}
	if len(c.Addresses) == 0 {
		return errors.New("no interface address")
	}
	if len(c.Peers) == 0 {
		return errors.New("no peer")
	}
	for i, p := range c.Peers {
		if _, err := key(p.PublicKey); err != nil {
			return fmt.Errorf("peer %d public key: %w", i+1, err)
		}
		if p.PresharedKey != "" {
			if _, err := key(p.PresharedKey); err != nil {
				return fmt.Errorf("peer %d preshared key: %w", i+1, err)
			}
		}
		if _, _, err := net.SplitHostPort(p.Endpoint); err != nil {
			return fmt.Errorf("peer %d endpoint %q: %w", i+1, p.Endpoint, err)
		}
		if len(p.AllowedIPs) == 0 {
			return fmt.Errorf("peer %d has no allowed IPs", i+1)
		}
	}
	return nil
}

// key decodes a base64 WireGuard key.
func key(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, errors.New("not base64")
	}
	if len(b) != 32 {
		return nil, fmt.Errorf("%d bytes, want 32", len(b))
	}
	return b, nil
}

func hexKey(s string) string {
	b, _ := key(s)
	return hex.EncodeToString(b)
}

// Parse reads WireGuard configurations from text: a wg-quick file (what
// WireGuard apps and routers export, also as a QR code), or a Surge
// profile's [WireGuard …] sections. It returns at least one valid
// configuration or an error. Names come from the text where it has them.
func Parse(text string) ([]Config, error) {
	sections := parseINI(text)
	var out []Config
	var errs []error
	if hasSection(sections, "interface") {
		c, err := parseQuick(sections)
		if err != nil {
			return nil, err
		}
		return []Config{c}, nil
	}
	names := surgeProxyNames(sections)
	for _, s := range sections {
		name, ok := strings.CutPrefix(s.name, "WireGuard ")
		if !ok {
			continue
		}
		c, err := parseSurge(s)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		c.Name = name
		if n := names[strings.TrimSpace(name)]; n != "" {
			c.Name = n
		}
		out = append(out, c)
	}
	if len(out) == 0 {
		if len(errs) > 0 {
			return nil, errors.Join(errs...)
		}
		return nil, errors.New("no WireGuard configuration found: expected [Interface] and [Peer] sections")
	}
	return out, nil
}

type section struct {
	name string
	keys []entry // in order; keys may repeat
}

type entry struct {
	key   string // lowercased
	name  string // the key as written
	value string
}

func parseINI(text string) []section {
	var out []section
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			out = append(out, section{name: strings.TrimSpace(line[1 : len(line)-1])})
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || len(out) == 0 {
			continue
		}
		s := &out[len(out)-1]
		k = strings.TrimSpace(k)
		s.keys = append(s.keys, entry{key: strings.ToLower(k), name: k, value: strings.TrimSpace(v)})
	}
	return out
}

func hasSection(sections []section, name string) bool {
	for _, s := range sections {
		if strings.EqualFold(s.name, name) {
			return true
		}
	}
	return false
}

func parseQuick(sections []section) (Config, error) {
	var c Config
	for _, s := range sections {
		switch strings.ToLower(s.name) {
		case "interface":
			for _, kv := range s.keys {
				var err error
				switch kv.key {
				case "privatekey":
					c.PrivateKey = kv.value
				case "address":
					c.Addresses, err = appendPrefixes(c.Addresses, kv.value, false)
				case "dns":
					for _, f := range splitList(kv.value) {
						// DNS may also list search domains; keep the servers.
						if a, err := netip.ParseAddr(f); err == nil {
							c.DNS = append(c.DNS, a)
						}
					}
				case "mtu":
					c.MTU, err = strconv.Atoi(kv.value)
				}
				if err != nil {
					return Config{}, fmt.Errorf("[Interface] %s: %w", kv.key, err)
				}
			}
		case "peer":
			var p Peer
			for _, kv := range s.keys {
				var err error
				switch kv.key {
				case "publickey":
					p.PublicKey = kv.value
				case "presharedkey":
					p.PresharedKey = kv.value
				case "endpoint":
					p.Endpoint = kv.value
				case "allowedips":
					p.AllowedIPs, err = appendPrefixes(p.AllowedIPs, kv.value, true)
				case "persistentkeepalive":
					if kv.value != "off" {
						p.Keepalive, err = strconv.Atoi(kv.value)
					}
				}
				if err != nil {
					return Config{}, fmt.Errorf("[Peer] %s: %w", kv.key, err)
				}
			}
			c.Peers = append(c.Peers, p)
		}
	}
	return c, c.Validate()
}

// parseSurge reads a Surge [WireGuard name] section:
//
//	private-key = …
//	self-ip = 192.168.11.6
//	dns-server = 1.1.1.1
//	mtu = 1420
//	peer = (public-key = …, allowed-ips = "0.0.0.0/0, ::/0", endpoint = host:port, preshared-key = …, keepalive = 25)
func parseSurge(s section) (Config, error) {
	var c Config
	for _, kv := range s.keys {
		var err error
		switch kv.key {
		case "private-key":
			c.PrivateKey = kv.value
		case "self-ip", "self-ip-v6":
			c.Addresses, err = appendPrefixes(c.Addresses, kv.value, false)
		case "dns-server":
			for _, f := range splitList(kv.value) {
				if a, err := netip.ParseAddr(f); err == nil {
					c.DNS = append(c.DNS, a)
				}
			}
		case "mtu":
			c.MTU, err = strconv.Atoi(kv.value)
		case "peer":
			var p Peer
			p, err = parseSurgePeer(kv.value)
			c.Peers = append(c.Peers, p)
		}
		if err != nil {
			return Config{}, fmt.Errorf("%s: %w", kv.key, err)
		}
	}
	return c, c.Validate()
}

func parseSurgePeer(v string) (Peer, error) {
	v = strings.TrimSpace(v)
	v = strings.TrimSuffix(strings.TrimPrefix(v, "("), ")")
	var p Peer
	for _, field := range splitOutsideQuotes(v) {
		k, val, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		val = strings.Trim(strings.TrimSpace(val), `"`)
		var err error
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "public-key":
			p.PublicKey = val
		case "preshared-key":
			p.PresharedKey = val
		case "endpoint":
			p.Endpoint = val
		case "allowed-ips":
			p.AllowedIPs, err = appendPrefixes(p.AllowedIPs, val, true)
		case "keepalive":
			p.Keepalive, err = strconv.Atoi(val)
		}
		if err != nil {
			return Peer{}, fmt.Errorf("%s: %w", strings.TrimSpace(k), err)
		}
	}
	return p, nil
}

// surgeProxyNames maps section names to the [Proxy] names that use them:
// "WG-Home-CU = wireguard, section-name=E2564508" names E2564508.
func surgeProxyNames(sections []section) map[string]string {
	names := map[string]string{}
	for _, s := range sections {
		if !strings.EqualFold(s.name, "proxy") {
			continue
		}
		for _, kv := range s.keys {
			fields := strings.Split(kv.value, ",")
			if len(fields) == 0 || !strings.EqualFold(strings.TrimSpace(fields[0]), "wireguard") {
				continue
			}
			for _, f := range fields[1:] {
				if k, v, ok := strings.Cut(f, "="); ok && strings.TrimSpace(k) == "section-name" {
					names[strings.TrimSpace(v)] = kv.name
				}
			}
		}
	}
	return names
}

func splitOutsideQuotes(s string) []string {
	var out []string
	quoted, start := false, 0
	for i, r := range s {
		switch r {
		case '"':
			quoted = !quoted
		case ',':
			if !quoted {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

func splitList(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// appendPrefixes parses a comma-separated list of addresses or prefixes.
// A bare interface address is a host route; a bare allowed IP too.
func appendPrefixes(dst []netip.Prefix, s string, allowed bool) ([]netip.Prefix, error) {
	for _, f := range splitList(s) {
		if p, err := netip.ParsePrefix(f); err == nil {
			if allowed {
				p = p.Masked()
			}
			dst = append(dst, p)
			continue
		}
		a, err := netip.ParseAddr(f)
		if err != nil {
			return nil, fmt.Errorf("%q is not an address", f)
		}
		dst = append(dst, netip.PrefixFrom(a, a.BitLen()))
	}
	return dst, nil
}
