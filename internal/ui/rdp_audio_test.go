package ui

import (
	"strings"
	"testing"

	"github.com/dyike/mirage/pkg/media/audio"
	"github.com/dyike/mirage/internal/session"
)

func TestRDPAudioDescriptionDistinguishesReceivingFromPlaying(t *testing.T) {
	for _, tc := range []struct {
		s    session.RDPAudioStatus
		want string
	}{
		{session.RDPAudioStatus{}, "Disabled"},
		{session.RDPAudioStatus{Enabled: true}, "Waiting"},
		{session.RDPAudioStatus{Enabled: true, ReceivedBytes: 4}, "Preparing"},
		{session.RDPAudioStatus{Enabled: true, ReceivedBytes: 4, Playback: audio.PlaybackStatus{Error: "device unavailable"}}, "device unavailable"},
		{session.RDPAudioStatus{Enabled: true, ReceivedBytes: 4, Playback: audio.PlaybackStatus{StartRequested: true, RunningKnown: true}}, "not running"},
		{session.RDPAudioStatus{Enabled: true, ReceivedBytes: 4, SampleRate: 44100, Channels: 2, Playback: audio.PlaybackStatus{StartRequested: true, RunningKnown: true, Running: true}}, "Playing · 44100 Hz · 2 channels"},
	} {
		if got := rdpAudioDescription(tc.s); !strings.Contains(got, tc.want) {
			t.Fatalf("%+v: %q want %q", tc.s, got, tc.want)
		}
	}
}
