package discovery

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/dyike/mirage/internal/connection"
)

const (
	lanScanDuration = 6 * time.Second
	lanProbeTimeout = 300 * time.Millisecond
	lanWorkers      = 64
	lanHostLimit    = 1024
)

type desktopPort struct {
	port     uint16
	protocol string
}

var desktopPorts = [...]desktopPort{
	{3389, connection.ProtocolRDP},
	{3390, connection.ProtocolRDP}, // GNOME desktop sharing alongside remote login.
	{5900, connection.ProtocolVNC},
	{5901, connection.ProtocolVNC}, // Common first virtual VNC desktop on Linux.
}

func localLANHosts() ([]netip.Addr, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var prefixes []netip.Prefix
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 || iface.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			prefix, err := netip.ParsePrefix(address.String())
			if err == nil && prefix.Addr().Is4() && (prefix.Addr().IsPrivate() || prefix.Addr().IsLinkLocalUnicast()) {
				prefixes = append(prefixes, prefix)
			}
		}
	}
	return lanHosts(prefixes), nil
}

func lanHosts(prefixes []netip.Prefix) []netip.Addr {
	seen := map[netip.Addr]bool{}
	for _, prefix := range prefixes {
		seen[prefix.Addr()] = true // Do not probe any of this machine's addresses.
	}
	var hosts []netip.Addr
	for _, prefix := range prefixes {
		if !prefix.Addr().Is4() || prefix.Bits() >= 31 || (!prefix.Addr().IsPrivate() && !prefix.Addr().IsLinkLocalUnicast()) {
			continue
		}
		// Bound large LANs to the local /24, rather than sweeping a corporate
		// /8, a VPN route or thousands of unrelated addresses on every refresh.
		if prefix.Bits() < 24 {
			prefix = netip.PrefixFrom(prefix.Addr(), 24)
		}
		prefix = prefix.Masked()
		for address := prefix.Addr().Next(); prefix.Contains(address.Next()); address = address.Next() {
			if !seen[address] {
				seen[address] = true
				hosts = append(hosts, address)
				if len(hosts) == lanHostLimit {
					return hosts
				}
			}
		}
	}
	return hosts
}

func browseLAN(ctx context.Context) ([]Service, error) {
	hosts, err := localLANHosts()
	if err != nil {
		return nil, err
	}
	return probeLANHosts(ctx, hosts, desktopPorts[:])
}

func probeLANHosts(parent context.Context, hosts []netip.Addr, ports []desktopPort) ([]Service, error) {
	ctx, cancel := context.WithTimeout(parent, lanScanDuration)
	defer cancel()
	type job struct {
		address netip.Addr
		service desktopPort
	}
	type result struct {
		service Service
		err     error
	}
	jobs := make(chan job)
	results := make(chan result, lanWorkers)
	var workers sync.WaitGroup
	for range min(lanWorkers, len(hosts)*len(ports)) {
		workers.Go(func() {
			for task := range jobs {
				if ctx.Err() != nil {
					return
				}
				host := net.JoinHostPort(task.address.String(), strconv.Itoa(int(task.service.port)))
				probeCtx, stop := context.WithTimeout(ctx, lanProbeTimeout)
				valid, name, err := probeDesktop(probeCtx, host, task.service.protocol)
				stop()
				if valid {
					if name == "" {
						name = task.address.String()
					}
					results <- result{service: Service{Name: name, Host: host, Proto: task.service.protocol}}
				} else if errors.Is(err, os.ErrPermission) {
					results <- result{err: err}
				}
			}
		})
	}
	go func() {
		defer close(jobs)
		for _, address := range hosts {
			for _, service := range ports {
				select {
				case jobs <- job{address, service}:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	go func() {
		workers.Wait()
		close(results)
	}()
	var found []Service
	var permission error
	for result := range results {
		if result.err != nil {
			permission = result.err
		} else {
			found = append(found, result.service)
		}
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	return found, permission
}

func probeDesktop(ctx context.Context, host, protocol string) (bool, string, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", host)
	if err != nil {
		return false, "", err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline := time.Now().Add(lanProbeTimeout)
	if due, ok := ctx.Deadline(); ok && due.Before(deadline) {
		deadline = due
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return false, "", err
	}
	if protocol == connection.ProtocolVNC {
		var greeting [12]byte
		if _, err := io.ReadFull(conn, greeting[:]); err != nil {
			return false, "", err
		}
		if string(greeting[:4]) != "RFB " || greeting[7] != '.' || greeting[11] != '\n' {
			return false, "", nil
		}
		for _, i := range []int{4, 5, 6, 8, 9, 10} {
			if greeting[i] < '0' || greeting[i] > '9' {
				return false, "", nil
			}
		}
		return true, "", nil
	}
	// Only negotiate the transport (TLS/CredSSP). Discovery never supplies
	// credentials, attempts authentication or enters a desktop session.
	request := []byte{3, 0, 0, 19, 14, 0xe0, 0, 0, 0, 0, 0, 1, 0, 8, 0, 3, 0, 0, 0}
	if _, err := io.Copy(conn, bytes.NewReader(request)); err != nil {
		return false, "", err
	}
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return false, "", err
	}
	length := int(binary.BigEndian.Uint16(header[2:]))
	if header[0] != 3 || header[1] != 0 || (length != 11 && length != 19) {
		return false, "", nil
	}
	confirm := make([]byte, length-4)
	if _, err := io.ReadFull(conn, confirm); err != nil {
		return false, "", err
	}
	if int(confirm[0])+1 != len(confirm) || confirm[1] != 0xd0 || confirm[2] != 0 || confirm[3] != 0 || confirm[6] != 0 {
		return false, "", nil
	}
	if len(confirm) == 7 {
		return true, "", nil
	}
	if (confirm[7] != 2 && confirm[7] != 3) || binary.LittleEndian.Uint16(confirm[9:11]) != 8 {
		return false, "", nil
	}
	selected := binary.LittleEndian.Uint32(confirm[11:15])
	if confirm[7] == 2 && (selected == 1 || selected == 2) {
		// A TLS failure only loses the label, not an already identified RDP
		// service. Reading the certificate never authenticates or trusts it.
		return true, rdpCertificateName(ctx, conn), nil
	}
	return true, "", nil
}
