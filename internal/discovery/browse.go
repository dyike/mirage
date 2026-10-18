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
