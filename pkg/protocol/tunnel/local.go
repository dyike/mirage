package tunnel

import (
	"net"
	"net/netip"
)

// OnLocalNetwork reports whether addr is on a network one of this device's
// interfaces is attached to, or is this device. Point-to-point interfaces
// (system VPNs, proxies' virtual interfaces) don't count: a server behind
// one is still remote.
func OnLocalNetwork(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if addr.IsLoopback() {
		return true
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(n.IP)
			if !ok {
				continue
			}
			ones, _ := n.Mask.Size()
			if netip.PrefixFrom(ip.Unmap(), ones).Contains(addr) {
				return true
			}
		}
	}
	return false
}
