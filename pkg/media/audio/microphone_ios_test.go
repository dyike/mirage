package audio

import (
	"context"
	"io"
	"os"
	"testing"
	"time"
)

// Run in the signed app's microphone-enabled test host on a physical iPad.
func TestIOSMicrophoneWithPlayback(t *testing.T) {
	if os.Getenv("MIRAGE_TEST_IOS_MICROPHONE") != "1" {
		t.Skip("requires an authorized microphone on an iOS device")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	m, err := OpenMicrophone(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	player, err := NewPCM(48000, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer player.Close()
	if s := CurrentOutput(); s.Category != "AVAudioSessionCategoryPlayAndRecord" {
		t.Fatalf("duplex session: %+v", s)
	}
	if err := player.Push(make([]byte, 3840)); err != nil {
		t.Fatal(err)
	}
	var block [inputBufferBytes]byte
	if _, err := io.ReadFull(m, block[:]); err != nil {
		t.Fatal(err)
	}
	m.Close()
	if s := CurrentOutput(); s.Category != "AVAudioSessionCategoryPlayback" {
		t.Fatalf("playback after stop: %+v", s)
	}
}
