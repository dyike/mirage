package session

import (
	"errors"
	"testing"
	"time"

	"github.com/dyike/mirage/pkg/media/audio"
)

type recordingPCMPlayback struct {
	frames [][]byte
	closed bool
	err    error
}

func (p *recordingPCMPlayback) Push(b []byte) error {
	p.frames = append(p.frames, append([]byte(nil), b...))
	return p.err
}
func (p *recordingPCMPlayback) Close() { p.closed = true }
func (p *recordingPCMPlayback) Status() audio.PlaybackStatus {
	return audio.PlaybackStatus{StartRequested: len(p.frames) > 0, RunningKnown: true, Running: !p.closed}
}

func TestRDPPCMFormatSwitchAndShutdown(t *testing.T) {
	var players []*recordingPCMPlayback
	o := &pcmOutput{enabled: true, newPlayer: func(int, int) (pcmPlayback, error) {
		p := &recordingPCMPlayback{}
		players = append(players, p)
		return p, nil
	}}
	pcm := []byte{1, 2, 3, 4}
	o.push(44100, 2, pcm)
	o.push(44100, 2, pcm)
	if len(players) != 1 || len(players[0].frames) != 2 {
		t.Fatal("recreated player for each packet")
	}
	o.push(48000, 1, pcm)
	if len(players) != 2 || !players[0].closed || players[1].closed {
		t.Fatal("format switch leaked previous player")
	}
	s := o.status()
	if s.ReceivedBytes != 12 || s.SampleRate != 48000 || s.Channels != 1 || !s.Playback.Running {
		t.Fatal(s)
	}
	o.close()
	o.close()
	o.push(48000, 1, pcm)
	if !players[1].closed || len(players[1].frames) != 1 || o.status().ReceivedBytes != 12 {
		t.Fatal("shutdown accepted more audio")
	}
}

func TestRDPAudioFailureReportedOnceAndRecovers(t *testing.T) {
	unavailable := errors.New("no output device")
	var failure error = unavailable
	var reports []error
	player := &recordingPCMPlayback{}
	o := &pcmOutput{enabled: true, newPlayer: func(int, int) (pcmPlayback, error) {
		if failure != nil {
			return nil, failure
		}
		return player, nil
	}}
	o.onError = func(err error) { reports = append(reports, err); o.status() } // callback must not hold the output lock
	for range 3 {
		o.push(48000, 2, []byte{1, 2, 3, 4})
	}
	if len(reports) != 1 || o.status().Playback.Error != unavailable.Error() {
		t.Fatal("output failure swallowed or repeated", reports, o.status())
	}
	failure = nil
	o.push(48000, 2, []byte{1, 2, 3, 4})
	if o.status().Playback.Error != "" || !o.status().Playback.Running {
		t.Fatal("output failed to recover", o.status())
	}
	player.err = errors.New("device lost")
	o.push(48000, 2, []byte{1, 2, 3, 4})
	if len(reports) != 2 || !player.closed || o.player != nil || o.status().Playback.Error != player.err.Error() {
		t.Fatal("push failure swallowed or leaked player")
	}
}

func TestIdlePCMOutputReopensOnNextSound(t *testing.T) {
	players := 0
	o := &pcmOutput{idleAfter: 20 * time.Millisecond, newPlayer: func(int, int) (pcmPlayback, error) {
		players++
		return &recordingPCMPlayback{}, nil
	}}
	defer o.close()
	pcm := []byte{1, 2, 3, 4}
	o.push(48000, 2, pcm)
	deadline := time.Now().Add(time.Second)
	for o.status().Playback.Running {
		if time.Now().After(deadline) {
			t.Fatal("silent output still running")
		}
		time.Sleep(time.Millisecond)
	}
	o.push(48000, 2, pcm)
	if players != 2 || o.status().ReceivedBytes != 8 {
		t.Fatal("audio did not restart")
	}
}
