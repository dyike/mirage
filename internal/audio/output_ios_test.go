//go:build ios

package audio

import (
	"testing"
	"time"
)

func TestIOSPlaybackSession(t *testing.T) {
	// Reading diagnostics must not acquire a playback session.
	if s := CurrentOutput(); !s.Available || s.Error != "" {
		t.Fatalf("output diagnostics: %+v", s)
	}
	if outputUsers != 0 {
		t.Fatal("diagnostics activated playback")
	}
	p, err := NewPCM(48000, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	q, err := NewPCM(48000, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if s := CurrentOutput(); s.Category != "AVAudioSessionCategoryPlayback" || s.Error != "" {
		t.Fatalf("playback category not configured: %+v", s)
	}
	p.Close()
	p.Close()
	if outputUsers != 1 {
		t.Fatal("closing one player released another player's session")
	}
	if err := q.Push(make([]byte, 3840)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && q.Status().Completed == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if s := q.Status(); s.Completed != 1 || s.Error != "" {
		t.Fatalf("remaining player stopped: %+v", s)
	}
	q.Close()
	q.Close()
	if outputUsers != 0 {
		t.Fatal("last player retained the audio session")
	}
}
