package connection

import (
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestProfilePreservesStoredConnectionFormat(t *testing.T) {
	var profile Profile
	data := []byte(`{"id":"saved","name":"Studio","host":"studio.local:5900","user":"tester","proto":"mac","quality":"auto","clipboard":true,"favorite":true,"remember":true}`)
	if err := json.Unmarshal(data, &profile); err != nil {
		t.Fatal(err)
	}
	if profile.ID != "saved" || profile.Title() != "Studio" || profile.Proto != ProtocolMac || profile.Quality != QualityAuto || !profile.Clip || !profile.Favorite || !profile.Remember {
		t.Fatalf("stored connection changed: %+v", profile)
	}
	if profile.VideoPresetKey() != VideoAuto || profile.VideoBitrateLimit() != 0 {
		t.Fatal("old connections must retain uncapped local Auto video")
	}
	profile.Name = ""
	if profile.Title() != profile.Host {
		t.Fatal("unnamed profile did not fall back to its host")
	}
}

func TestNewIDPreservesIdentifierFormat(t *testing.T) {
	identifier := NewID()
	decoded, err := hex.DecodeString(identifier)
	if err != nil || len(decoded) != 8 {
		t.Fatalf("unexpected connection ID format: %q", identifier)
	}
}
