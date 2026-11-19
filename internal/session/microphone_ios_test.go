package session

import (
	"testing"

	"github.com/dyike/mirage/internal/connection"
)

func TestIOSOffersMicrophoneInBothLinuxServerModes(t *testing.T) {
	for _, protocol := range []string{connection.ProtocolVNC, connection.ProtocolMac} {
		cfg := sessionConfig(connection.Profile{Proto: protocol}, "", Callbacks{})
		if !cfg.Microphone {
			t.Fatalf("%s session omitted microphone capability", protocol)
		}
	}
}
