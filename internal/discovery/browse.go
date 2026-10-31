package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/dyike/mirage/internal/connection"
)

type Service struct {
	Name, Host, Proto string
}

// Browse combines advertised services with protocol probes on directly attached
// IPv4 LANs. A desktop does not need to publish a Bonjour service to be found.
func Browse(ctx context.Context) ([]Service, error) {
	found, err := browseSources(ctx, browseLAN, browseServices)
	if err != nil {
		return found, err
	}
	resolveComputerNames(ctx, found, net.DefaultResolver.LookupAddr)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sortServices(found)
	return found, nil
}

func browseSources(ctx context.Context, sources ...func(context.Context) ([]Service, error)) ([]Service, error) {
	type result struct {
		index int
		found []Service
		err   error
	}
	results := make(chan result, len(sources))
	for i, source := range sources {
		go func() {
			found, err := source(ctx)
			results <- result{i, found, err}
		}()
	}
	ordered := make([][]Service, len(sources))
	var failures []error
	for range sources {
		result := <-results
		ordered[result.index] = result.found
		if result.err != nil {
			failures = append(failures, result.err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Prefer Bonjour's instance name over a probe's certificate or IP label,
	// independently of completion order.
	byEndpoint := map[string]Service{}
	for _, found := range ordered {
		for _, service := range found {
			byEndpoint[service.Proto+"/"+service.Host] = service
		}
	}
	found := make([]Service, 0, len(byEndpoint))
	for _, service := range byEndpoint {
		found = append(found, service)
	}
	sortServices(found)
	if len(found) == 0 {
		return found, errors.Join(failures...)
	}
	return found, nil
}

func sortServices(found []Service) {
	slices.SortFunc(found, func(a, b Service) int {
		if n := strings.Compare(a.Name, b.Name); n != 0 {
			return n
		}
		return strings.Compare(a.Proto+"/"+a.Host, b.Proto+"/"+b.Host)
	})
}

type discoveredService struct {
	name, target, protocol string
	port                   uint16
}

type discoveryRecords struct {
	services  map[string]discoveredService
	addresses map[string]net.IP
}

func (records *discoveryRecords) ingest(packet []byte) {
	var message dnsmessage.Message
	if message.Unpack(packet) != nil {
		return
	}
	for _, resource := range append(message.Answers, message.Additionals...) {
		name := strings.ToLower(resource.Header.Name.String())
		switch body := resource.Body.(type) {
		case *dnsmessage.SRVResource:
			protocol, suffix := connection.ProtocolVNC, "._rfb._tcp.local."
			if strings.HasSuffix(name, "._rdp._tcp.local.") {
				protocol, suffix = connection.ProtocolRDP, "._rdp._tcp.local."
			}
			if !strings.HasSuffix(name, suffix) {
				continue
			}
			if resource.Header.TTL == 0 {
				delete(records.services, name)
				continue
			}
			records.services[name] = discoveredService{
				name:   resource.Header.Name.String()[:len(name)-len(suffix)],
				target: strings.ToLower(body.Target.String()), port: body.Port, protocol: protocol,
			}
		case *dnsmessage.AResource:
			records.addresses[name] = net.IPv4(body.A[0], body.A[1], body.A[2], body.A[3])
		}
	}
}

func (records *discoveryRecords) connections() []Service {
	var found []Service
	for _, service := range records.services {
		if service.port == 0 {
			continue
		}
		host := strings.TrimSuffix(service.target, ".")
		if address := records.addresses[service.target]; address != nil {
			host = address.String()
		}
		found = append(found, Service{Name: service.name, Host: net.JoinHostPort(host, fmt.Sprint(service.port)), Proto: service.protocol})
	}
	slices.SortFunc(found, func(left, right Service) int { return strings.Compare(left.Name, right.Name) })
	return found
}

func browseMulticast(ctx context.Context) ([]Service, error) {
	address := &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}
	conn, err := net.ListenMulticastUDP("udp4", nil, address)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	message := dnsmessage.Message{}
	for _, service := range []string{"_rfb._tcp.local.", "_rdp._tcp.local."} {
		message.Questions = append(message.Questions, dnsmessage.Question{Name: dnsmessage.MustNewName(service), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET})
	}
	query, err := message.Pack()
	if err != nil {
		return nil, err
	}
	if _, err := conn.WriteToUDP(query, address); err != nil {
		return nil, err
	}
	conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	records := discoveryRecords{services: map[string]discoveredService{}, addresses: map[string]net.IP{}}
	packet := make([]byte, 65535)
	for {
		length, _, err := conn.ReadFromUDP(packet)
		if err != nil {
			var timeout net.Error
			if errors.As(err, &timeout) && timeout.Timeout() {
				return records.connections(), nil
			}
			return nil, err
		}
		records.ingest(packet[:length])
	}
}
