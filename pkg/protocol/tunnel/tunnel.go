package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"syscall"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// Tunnel is a running WireGuard interface. Its connections exist only in
// this process; the system's routes are untouched.
type Tunnel struct {
	cfg   Config
	dev   *device.Device
	net   *netstack.Net
	addr  netip.Addr // the interface's first address of each family
	addr6 netip.Addr
}

// Start brings the tunnel up. Peer endpoints given as names are resolved
// by the system resolver, outside the tunnel. WireGuard has no connection
// to wait for: the first handshake happens with the first packet.
func Start(ctx context.Context, cfg Config) (*Tunnel, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	var local []netip.Addr
	t := &Tunnel{cfg: cfg}
	for _, p := range cfg.Addresses {
		a := p.Addr().Unmap()
		local = append(local, a)
		if a.Is4() && !t.addr.IsValid() {
			t.addr = a
		} else if a.Is6() && !t.addr6.IsValid() {
			t.addr6 = a
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\n", hexKey(cfg.PrivateKey))
	for _, p := range cfg.Peers {
		endpoint, err := resolveEndpoint(ctx, p.Endpoint)
		if err != nil {
			return nil, fmt.Errorf("WireGuard endpoint %s: %w", p.Endpoint, err)
		}
		fmt.Fprintf(&b, "public_key=%s\nendpoint=%s\n", hexKey(p.PublicKey), endpoint)
		if p.PresharedKey != "" {
			fmt.Fprintf(&b, "preshared_key=%s\n", hexKey(p.PresharedKey))
		}
		keepalive := p.Keepalive
		if keepalive <= 0 {
			// Cross-province CGNAT/carrier UDP mappings often expire in 30-60 s.
			keepalive = 25
		}
		fmt.Fprintf(&b, "persistent_keepalive_interval=%d\n", keepalive)
		for _, n := range p.AllowedIPs {
			fmt.Fprintf(&b, "allowed_ip=%s\n", n)
		}
	}
	tun, tnet, err := netstack.CreateNetTUN(local, cfg.DNS, cfg.mtu())
	if err != nil {
		return nil, err
	}
	dev := device.NewDevice(tun, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	if err := dev.IpcSet(b.String()); err != nil {
		dev.Close()
		return nil, fmt.Errorf("WireGuard configuration: %w", err)
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return nil, err
	}
	t.dev, t.net = dev, tnet
	return t, nil
}

func resolveEndpoint(ctx context.Context, endpoint string) (netip.AddrPort, error) {
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		return netip.AddrPort{}, err
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("port %q", port)
	}
	if a, err := netip.ParseAddr(host); err == nil {
		return netip.AddrPortFrom(a.Unmap(), uint16(n)), nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return netip.AddrPort{}, err
	}
	// Prefer IPv4: the common case of a home router with a dynamic name.
	best := addrs[0]
	for _, a := range addrs {
		if a.Unmap().Is4() {
			best = a
			break
		}
	}
	return netip.AddrPortFrom(best.Unmap(), uint16(n)), nil
}

func (t *Tunnel) Config() Config { return t.cfg }

func (t *Tunnel) Close() error {
	t.dev.Close()
	return nil
}

// DialContext opens a TCP connection through the tunnel. A host name is
// resolved by the tunnel's DNS servers when it has some, otherwise by the
// system resolver.
func (t *Tunnel) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return nil, fmt.Errorf("tunnel: unsupported network %q", network)
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return nil, fmt.Errorf("tunnel: port %q", port)
	}
	addrs, err := t.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	var firstErr error
	for _, a := range addrs {
		c, err := t.net.DialContextTCPAddrPort(ctx, netip.AddrPortFrom(a, uint16(n)))
		if err == nil {
			return c, nil
		}
		if firstErr == nil {
			firstErr = err
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, &net.OpError{Op: "dial", Net: "tcp", Err: fmt.Errorf("through WireGuard %q: %w", t.cfg.Name, firstErr)}
}

func (t *Tunnel) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a.Unmap().WithZone("")}, nil
	}
	var addrs []netip.Addr
	if len(t.cfg.DNS) > 0 {
		names, err := t.net.LookupContextHost(ctx, host)
		if err != nil {
			return nil, err
		}
		for _, s := range names {
			if a, err := netip.ParseAddr(s); err == nil {
				addrs = append(addrs, a.Unmap())
			}
		}
	} else {
		found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		for _, a := range found {
			addrs = append(addrs, a.Unmap())
		}
	}
	// Only the families the interface has an address in can work.
	var usable []netip.Addr
	for _, a := range addrs {
		if (a.Is4() && t.addr.IsValid()) || (a.Is6() && t.addr6.IsValid()) {
			usable = append(usable, a)
		}
	}
	if len(usable) == 0 {
		return nil, fmt.Errorf("tunnel: no usable address for %s", host)
	}
	return usable, nil
}

// DialUDP opens a connected UDP socket through the tunnel. An unspecified
// local address takes the interface's own.
func (t *Tunnel) DialUDP(local, remote netip.AddrPort) (net.Conn, error) {
	remote = netip.AddrPortFrom(remote.Addr().Unmap(), remote.Port())
	if !local.Addr().IsValid() || local.Addr().IsUnspecified() {
		a := t.addr
		if remote.Addr().Is6() {
			a = t.addr6
		}
		local = netip.AddrPortFrom(a, local.Port())
	}
	c, err := t.net.DialUDPAddrPort(netip.AddrPortFrom(local.Addr().Unmap(), local.Port()), remote)
	if err != nil {
		return nil, err
	}
	return udpConn{c}, nil
}

// udpConn reports a refused port the way the system's sockets do, so
// callers can treat both alike (the media legs expect ECONNREFUSED while
// the server's port opens).
type udpConn struct{ net.Conn }

func (c udpConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	return n, refused(err)
}

func (c udpConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	return n, refused(err)
}

func refused(err error) error {
	var op *net.OpError
	if err != nil && errors.As(err, &op) && strings.Contains(op.Err.Error(), "refused") {
		op.Err = syscall.ECONNREFUSED
	}
	return err
}
