package ui

import (
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
)

func wheelClicks(s *screen) int {
	n := 0
	for _, ev := range s.input.(*recordedInput).q {
		if ev.buttons != 0 {
			n++ // each click is a press then a release
		}
	}
	return n
}

// twoFingerSwipe drags two fingers down by step every 10 ms, then lifts.
func twoFingerSwipe(s *screen, step float32, moves int, pause time.Duration) time.Duration {
	at := time.Second
	sendTouch(s, pointer.Press, 1, 100, 100, at)
	sendTouch(s, pointer.Press, 2, 150, 100, at+time.Millisecond)
	y := float32(100)
	for i := 0; i < moves; i++ {
		at += 10 * time.Millisecond
		y += step
		sendTouch(s, pointer.Drag, 1, 100, y, at)
		sendTouch(s, pointer.Drag, 2, 150, y, at)
	}
	at += pause
	sendTouch(s, pointer.Release, 1, 100, y, at)
	sendTouch(s, pointer.Release, 2, 150, y, at)
	return at
}

func glideFrames(s *screen, from time.Duration, frames int) {
	base := time.Unix(0, int64(from))
	for i := 0; i <= frames; i++ {
		s.glideTick(core.C{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: base.Add(time.Duration(i) * 16 * time.Millisecond)})
	}
}

func TestFlickKeepsScrollingAndDecelerates(t *testing.T) {
	s := touchScreen()
	s.mode, s.localMomentum = modeTouch, true
	lift := twoFingerSwipe(s, 20, 8, 0) // 2000 dp/s
	if !s.glide.active {
		t.Fatal("fast lift did not start momentum")
	}
	during := wheelClicks(s)
	glideFrames(s, lift, 30)
	early := wheelClicks(s) - during
	if early == 0 {
		t.Fatal("momentum sent no scrolling")
	}
	glideFrames(s, lift+500*time.Millisecond, 400)
	if s.glide.active {
		t.Fatal("momentum never stopped")
	}
	// A new touch stops a glide at once.
	twoFingerSwipe(s, 20, 8, 0)
	sendTouch(s, pointer.Press, 1, 300, 300, 5*time.Second)
	if s.glide.active {
		t.Fatal("touch did not stop the glide")
	}
}

func TestSlowOrPausedLiftDoesNotGlide(t *testing.T) {
	for name, tc := range map[string]struct {
		step  float32
		pause time.Duration
		rdp   bool
	}{"slow": {1, 0, true}, "paused": {20, 200 * time.Millisecond, true}, "mac": {20, 0, false}} {
		s := touchScreen()
		s.mode, s.localMomentum = modeTouch, tc.rdp
		twoFingerSwipe(s, tc.step, 8, tc.pause)
		if s.glide.active {
			t.Fatalf("%s: lift started momentum", name)
		}
	}
}
