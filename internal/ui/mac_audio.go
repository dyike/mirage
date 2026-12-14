package ui

import (
	"fmt"
	"github.com/dyike/mirage/pkg/media/audio"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func macAudioDescription(d rfb.MediaDiagnostics) string {
	if d.AudioError != "" {
		return d.AudioError
	}
	if d.Playback.Error != "" {
		return d.Playback.Error
	}
	if !d.AudioEnabled {
		if d.AudioState != "" {
			return d.AudioState
		}
		return "Waiting for audio negotiation"
	}
	if d.AudioPackets == 0 {
		return "Waiting for sound from the Mac"
	}
	if !d.Playback.StartRequested {
		return "Preparing audio output"
	}
	if d.Playback.RunningKnown && !d.Playback.Running {
		return "Audio output is not running"
	}
	if !d.Playback.RunningKnown {
		return "Receiving AAC-ELD; output state unknown"
	}
	return "Playing AAC-ELD · 48 kHz · stereo"
}

func audioOutputDescription(s audio.OutputStatus) string {
	if s.VolumeKnown {
		return fmt.Sprintf("%s / %.0f%%", s.Route, s.Volume*100)
	}
	return s.Route
}
