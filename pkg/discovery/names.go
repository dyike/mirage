package discovery

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"strings"
	"sync"
	"time"
	"unicode"
)

func rdpCertificateName(ctx context.Context, conn net.Conn) string {
	var name string
	client := tls.Client(conn, &tls.Config{
		MinVersion: tls.VersionTLS12,
		// Inspect the server's label only. Always abort in VerifyConnection:
		// discovery must not establish trust, save a pin or authenticate.
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) > 0 {
				cert := state.PeerCertificates[0]
				for _, candidate := range append(append([]string{}, cert.DNSNames...), cert.Subject.CommonName) {
					if name = computerName(candidate); name != "" {
						break
					}
				}
			}
			return errors.New("discovery: certificate inspection complete")
		},
	})
	_ = client.HandshakeContext(ctx)
	return name
}

func computerName(name string) string {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".")
	if name == "" || len(name) > 253 || net.ParseIP(name) != nil {
		return ""
	}
	switch strings.ToLower(name) {
	case "localhost", "localhost.localdomain", "rdp", "xrdp", "gnome", "gnome-remote-desktop":
		return ""
	}
	for _, char := range name {
		if !unicode.IsLetter(char) && !unicode.IsDigit(char) && char != '-' && char != '_' && char != '.' {
			return ""
		}
	}
	return name
}

// Only resolve actual discoveries, once per address. Reverse DNS is optional
// metadata with one shared time budget; it must never discard an online host.
func resolveComputerNames(parent context.Context, found []Service, lookup func(context.Context, string) ([]string, error)) {
	ctx, cancel := context.WithTimeout(parent, 800*time.Millisecond)
	defer cancel()
	byAddress := map[string][]int{}
	for i, service := range found {
		if service.Name != "" && net.ParseIP(service.Name) == nil {
			continue
		}
		address, _, err := net.SplitHostPort(service.Host)
		if err == nil && net.ParseIP(address) != nil {
			byAddress[address] = append(byAddress[address], i)
		}
	}
	var workers sync.WaitGroup
	slots := make(chan struct{}, 8)
	for address, indices := range byAddress {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			workers.Wait()
			return
		}
		workers.Go(func() {
			defer func() { <-slots }()
			names, _ := lookup(ctx, address)
			for _, candidate := range names {
				if name := computerName(candidate); name != "" {
					for _, i := range indices {
						found[i].Name = name
					}
					return
				}
			}
		})
	}
	workers.Wait()
}
