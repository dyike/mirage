//go:build windows && (amd64 || arm64)

package session

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/credentials"
	"github.com/dyike/mirage/internal/rfb"
	"github.com/dyike/mirage/internal/store"
)

// Explicit device test. The password stays in the system vault and is never
// printed or written to a fixture. This receives/plays audio and sends no input.
func TestSavedMacAudioPlayback(t *testing.T) {
	id := os.Getenv("MIRAGE_MAC_AUDIO_TEST_ID")
	if id == "" {
		t.Skip("set MIRAGE_MAC_AUDIO_TEST_ID to a saved Mac connection")
	}
	p, ok := store.Open().Get(id)
	if !ok || p.Proto != connection.ProtocolMac || !p.Remember {
		t.Fatal("need a saved Mac connection with remembered credentials")
	}
	p.Quality = connection.QualityAuto
	password, err := credentials.New().Get(id)
	if err != nil {
		t.Fatal("saved credential could not be read")
	}
	var mu sync.Mutex
	var latest rfb.MediaDiagnostics
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := Dial(ctx, p, password, Callbacks{OnMediaDiagnostics: func(d rfb.MediaDiagnostics) { mu.Lock(); latest = d; mu.Unlock() }})
	password = ""
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	defer func() {
		c.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("session did not stop")
		}
	}()
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			t.Fatalf("session ended: %v", err)
		case <-deadline.C:
			mu.Lock()
			d := latest
			mu.Unlock()
			t.Fatalf("no audio playback: state=%s packets=%d audio_error=%s playback=%+v", d.AudioState, d.AudioPackets, d.AudioError, d.Playback)
		case <-tick.C:
			mu.Lock()
			d := latest
			mu.Unlock()
			if d.AudioError != "" {
				t.Fatalf("audio failed: %s", d.AudioError)
			}
			if d.AudioPackets > 20 && d.Playback.Completed > 5 && d.Playback.Running {
				t.Logf("codec=%s hardware=%v conversion=%s audio_packets=%d played=%d output=%+v", d.Video.Codec, d.Video.Hardware, d.Video.Conversion, d.AudioPackets, d.Playback.Completed, d.Output)
				return
			}
		}
	}
}
