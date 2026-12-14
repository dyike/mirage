package tunnel

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/curve25519"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

func newKey(t *testing.T) (private, public string) {
	t.Helper()
	var k [32]byte
	rand.Read(k[:])
	pub, err := curve25519.X25519(k[:], curve25519.Basepoint)
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(k[:]), base64.StdEncoding.EncodeToString(pub)
}

// remote is the far side: a WireGuard peer on its own user-space stack,
// standing in for a home network.
type remote struct {
	net  *netstack.Net
	port int
	pub  string
}

func startRemote(t *testing.T, clientPub string) remote {
	t.Helper()
	priv, pub := newKey(t)
	tun, tnet, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr("192.168.5.181")}, nil, 1420)
	if err != nil {
		t.Fatal(err)
	}
	dev := device.NewDevice(tun, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	t.Cleanup(dev.Close)
	port := freeUDPPort(t)
	err = dev.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=%d\npublic_key=%s\nallowed_ip=192.168.11.6/32\n", hexKey(priv), port, hexKey(clientPub)))
	if err != nil {
		t.Fatal(err)
	}
	if err := dev.Up(); err != nil {
		t.Fatal(err)
	}
	return remote{net: tnet, port: port, pub: pub}
}

func freeUDPPort(t *testing.T) int {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}

func clientConfig(t *testing.T, priv string, r remote) Config {
	return Config{
		ID: "home", Name: "Home", PrivateKey: priv,
		Addresses: []netip.Prefix{netip.MustParsePrefix("192.168.11.6/32")},
		Peers: []Peer{{
			PublicKey: r.pub, Endpoint: fmt.Sprintf("localhost:%d", r.port),
			AllowedIPs: []netip.Prefix{netip.MustParsePrefix("192.168.5.0/24")}, Keepalive: 25,
		}},
	}
}

// The media stream works only when the server sees the port the viewer
// bound: the tunnel must carry it unchanged, which a proxy's NAT does not.
func TestTunnelKeepsPorts(t *testing.T) {
	priv, pub := newKey(t)
	r := startRemote(t, pub)
	ln, err := r.net.ListenTCPAddrPort(netip.MustParseAddrPort("192.168.5.181:5900"))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	udp, err := r.net.ListenUDPAddrPort(netip.MustParseAddrPort("192.168.5.181:5901"))
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		io.Copy(c, c)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tn, err := Start(ctx, clientConfig(t, priv, r))
	if err != nil {
		t.Fatal(err)
	}
	defer tn.Close()

	c, err := tn.DialContext(ctx, "tcp", "192.168.5.181:5900")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	local := c.LocalAddr().(*net.TCPAddr).AddrPort().Addr()
	if local != netip.MustParseAddr("192.168.11.6") {
		t.Fatalf("TCP local address %v, want the interface address", local)
	}
	c.Write([]byte("hello"))
	buf := make([]byte, 5)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("TCP echo %q, %v", buf, err)
	}

	leg, err := tn.DialUDP(netip.AddrPortFrom(local, 5901), netip.MustParseAddrPort("192.168.5.181:5901"))
	if err != nil {
		t.Fatal(err)
	}
	defer leg.Close()
	if _, err := leg.Write([]byte("rtcp")); err != nil {
		t.Fatal(err)
	}
	udp.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, from, err := udp.ReadFrom(buf)
	if err != nil {
		t.Fatal(err)
	}
	if got := from.(*net.UDPAddr).AddrPort(); got != netip.MustParseAddrPort("192.168.11.6:5901") {
		t.Fatalf("server saw %v (%q), want 192.168.11.6:5901", got, buf[:n])
	}
	// The server sends to the fixed port, not to an address it learned.
	if _, err := udp.WriteTo([]byte("rtp!"), net.UDPAddrFromAddrPort(netip.MustParseAddrPort("192.168.11.6:5901"))); err != nil {
		t.Fatal(err)
	}
	leg.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err := leg.Read(buf); err != nil || string(buf[:n]) != "rtp!" {
		t.Fatalf("UDP read %q, %v", buf[:n], err)
	}
}

func TestTunnelReportsRefusedPort(t *testing.T) {
	err := refused(&net.OpError{Op: "read", Err: errors.New("connection was refused")})
	if !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("%v is not ECONNREFUSED", err)
	}
	if err := refused(&net.OpError{Op: "read", Err: errors.New("i/o timeout")}); errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatal("a timeout became ECONNREFUSED")
	}
}

func TestPoolReusesTunnel(t *testing.T) {
	priv, pub := newKey(t)
	r := startRemote(t, pub)
	cfg := clientConfig(t, priv, r)
	var p Pool
	defer p.Close()
	ctx := context.Background()
	a, releaseA, err := p.Acquire(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	b, releaseB, err := p.Acquire(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("same configuration started a second tunnel")
	}
	releaseA()
	releaseB()
	c, releaseC, err := p.Acquire(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if c != a {
		t.Fatal("an idle tunnel was not reused")
	}
	releaseC()
	cfg.Peers[0].Keepalive = 10
	d, releaseD, err := p.Acquire(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseD()
	if d == a {
		t.Fatal("a changed configuration reused the old tunnel")
	}
}
