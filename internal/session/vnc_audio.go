package session

import (
	"encoding/binary"
	"github.com/dyike/mirage/pkg/media/audio"
	"github.com/dyike/mirage/internal/inputtrace"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"time"
)

func (c *Client) VNCAudioStatus() (rfb.AudioStatus, RDPAudioStatus, bool) {
	remote, ok := c.client.(*rfb.Client)
	if !ok || c.audio == nil {
		return rfb.AudioStatus{}, RDPAudioStatus{}, false
	}
	return remote.AudioStatus(), c.audio.status(), true
}

// Diagnostic amplitude only: never retain or write the remote audio samples.
type vncAudioTrace struct {
	enabled                bool
	packets, peak, audible int
	lastSignal             time.Time
}

func (v *vncAudioTrace) push(out *pcmOutput, pcm []byte) {
	if !v.enabled {
		return
	}
	signal := false
	for i := 0; i+1 < len(pcm); i += 2 {
		sample := int(int16(binary.LittleEndian.Uint16(pcm[i:])))
		if sample < 0 {
			sample = -sample
		}
		v.peak = max(v.peak, sample)
		if sample != 0 {
			v.audible++
			signal = true
		}
	}
	if signal {
		v.lastSignal = time.Now()
	}
	v.packets++
	if v.packets != 1 && v.packets%50 != 0 {
		return
	}
	inputtrace.Video("vnc-audio", struct {
		RDPAudioStatus
		PeakS16, NonzeroSamples int
		LastSignal              time.Time
		Output                  audio.OutputStatus
	}{out.status(), v.peak, v.audible, v.lastSignal, audio.CurrentOutput()})
	v.peak, v.audible = 0, 0
}
