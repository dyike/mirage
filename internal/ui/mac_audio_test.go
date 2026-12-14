package ui

import (
	"github.com/dyike/mirage/pkg/media/audio"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"strings"
	"testing"
)

func TestMacAudioDistinguishesReceivingFromPlaying(t *testing.T) {
	for _, tc := range []struct {
		d    rfb.MediaDiagnostics
		want string
	}{
		{rfb.MediaDiagnostics{}, "Waiting"},
		{rfb.MediaDiagnostics{AudioEnabled: true}, "Waiting for sound"},
		{rfb.MediaDiagnostics{AudioEnabled: true, AudioPackets: 1}, "Preparing"},
		{rfb.MediaDiagnostics{AudioEnabled: true, AudioPackets: 1, Playback: audio.PlaybackStatus{StartRequested: true, RunningKnown: true}}, "not running"},
		{rfb.MediaDiagnostics{AudioEnabled: true, AudioPackets: 1, Playback: audio.PlaybackStatus{StartRequested: true, RunningKnown: true, Running: true}}, "Playing AAC-ELD"},
		{rfb.MediaDiagnostics{AudioError: "decoder failed"}, "decoder failed"},
	} {
		if got := macAudioDescription(tc.d); !strings.Contains(got, tc.want) {
			t.Fatalf("%q want %q", got, tc.want)
		}
	}
	if got := audioOutputDescription(audio.OutputStatus{Available: true, Route: "System default output"}); strings.Contains(got, "0%") {
		t.Fatal("unknown volume displayed as muted")
	}
	if got := audioOutputDescription(audio.OutputStatus{Available: true, Route: "BluetoothA2DPOutput", VolumeKnown: true, Volume: .5}); !strings.Contains(got, "50%") {
		t.Fatal(got)
	}
}
