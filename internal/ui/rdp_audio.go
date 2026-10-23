package ui

import (
	"fmt"

	"github.com/dyike/mirage/internal/session"
)

func rdpAudioDescription(s session.RDPAudioStatus) string {
	if !s.Enabled {
		return "Disabled for this connection"
	}
	if s.Playback.Error != "" {
		return s.Playback.Error
	}
	if s.ReceivedBytes == 0 {
		return "Waiting for sound from the remote PC"
	}
	if !s.Playback.StartRequested {
		return "Preparing audio output"
	}
	if s.Playback.RunningKnown && !s.Playback.Running {
		return "Audio output is not running"
	}
	return fmt.Sprintf("Playing · %d Hz · %d channels", s.SampleRate, s.Channels)
}
