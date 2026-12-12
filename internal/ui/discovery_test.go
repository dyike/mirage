package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/discovery"
)

func TestDiscoveryShowsUnsavedNearbyBesideSavedCards(t *testing.T) {
	a := testApp(t)
	pc, err := a.store.Put(connection.Profile{Name: "Work PC", Host: "192.168.5.149", Proto: connection.ProtocolRDP})
	if err != nil {
		t.Fatal(err)
	}
	a.found = []discovery.Service{
		{Name: "192.168.5.149", Host: "192.168.5.149:3389", Proto: connection.ProtocolRDP},
		{Name: "Linux Desktop", Host: "192.168.5.150:5901", Proto: connection.ProtocolVNC},
	}
	// The default "All" phone list keeps saved cards clean without mixing Nearby items.
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()
	if found := a.lib.discovered(); len(found) != 1 || found[0].Proto != connection.ProtocolVNC {
		t.Fatalf("home should offer only unsaved services: %+v", found)
	}
	h.control(t, "Connect to Work PC", semantic.Button)
	if hasSessionControl(h, "Add Linux Desktop") {
		t.Fatal("Nearby item should not be mixed into the default All list")
	}
	h.click(t, "Connect to Work PC", semantic.Button)
	if a.prompt == nil || a.prompt.c.ID != pc.ID || a.editor != nil {
		t.Fatal("saved discovery did not use its saved connection")
	}
	a.prompt = nil
	h.frame()
	// Opening the ••• menu and choosing Nearby reveals discovered LAN hosts.
	h.click(t, "Library options", semantic.Button)
	h.click(t, "Filter: Nearby", semantic.Button)
	h.click(t, "Add Linux Desktop", semantic.Button)
	if a.editor == nil || a.editor.c.Host != "192.168.5.150:5901" || a.editor.c.Proto != connection.ProtocolVNC {
		t.Fatal("new Linux VNC discovery did not retain its protocol and port")
	}
}

func TestDiscoveryMatchesSavedDefaultPortsAndMacVNCAdvertisements(t *testing.T) {
	for _, test := range []struct {
		host, protocol, peer, peerProtocol string
		match                              bool
	}{
		{"192.168.5.149", connection.ProtocolRDP, "192.168.5.149:3389", connection.ProtocolRDP, true},
		{"192.168.5.149", connection.ProtocolRDP, "192.168.5.149:3390", connection.ProtocolRDP, false},
		{"Mac-Mini.local", connection.ProtocolMac, "mac-mini.local.:5900", connection.ProtocolVNC, true},
		{"192.168.5.150", connection.ProtocolVNC, "192.168.5.150:5901", connection.ProtocolVNC, false},
		{"192.168.5.149:3389", connection.ProtocolRDP, "192.168.5.149:3389", connection.ProtocolVNC, false},
	} {
		match := discoveryEndpoint(test.host, test.protocol) == discoveryEndpoint(test.peer, test.peerProtocol)
		if match != test.match {
			t.Fatalf("%s/%s versus %s/%s: match=%v", test.protocol, test.host, test.peerProtocol, test.peer, match)
		}
	}
}
