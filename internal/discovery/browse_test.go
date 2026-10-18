package discovery

import (
	"net"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/dyike/mirage/internal/connection"
)

func TestDiscoveryCombinesSeparateResponses(t *testing.T) {
	records := discoveryRecords{services: map[string]discoveredService{}, addresses: map[string]net.IP{}}
	service := dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("Study Mac._rfb._tcp.local."), Type: dnsmessage.TypeSRV, Class: dnsmessage.ClassINET, TTL: 120}, Body: &dnsmessage.SRVResource{Target: dnsmessage.MustNewName("Study-Mac.local."), Port: 5901}}
	packet, err := (&dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Answers: []dnsmessage.Resource{service}}).Pack()
	if err != nil {
		t.Fatal(err)
	}
	records.ingest(packet)
	packet, err = (&dnsmessage.Message{Header: dnsmessage.Header{Response: true}, Additionals: []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("study-mac.local."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 120}, Body: &dnsmessage.AResource{A: [4]byte{192, 168, 5, 82}}}}}).Pack()
	if err != nil {
		t.Fatal(err)
	}
	records.ingest(packet)
	found := records.connections()
	if len(found) != 1 || found[0].Host != "192.168.5.82:5901" || found[0].Name != "Study Mac" || found[0].Proto != connection.ProtocolVNC {
		t.Fatalf("found: %+v", found)
	}
	service.Header.TTL = 0
	packet, err = (&dnsmessage.Message{Answers: []dnsmessage.Resource{service}}).Pack()
	if err != nil {
		t.Fatal(err)
	}
	records.ingest(packet)
	if len(records.connections()) != 0 {
		t.Fatal("goodbye record was not removed")
	}
	records.ingest([]byte("malformed"))
}
