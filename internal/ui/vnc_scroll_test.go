package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func TestVNCWheelPreservesFramebufferCoordinates(t *testing.T) {
	s := touchScreen()
	s.wheelDistanceFactor = 6
	pos := image.Pt(2100, 300)
	s.wheel(core.C{}, f32.Pt(0, scrollStep*6), pos)
	q := s.input.(*recordedInput).q
	if len(q) != 2 || q[0].buttons != rfb.ButtonWheelDown || q[1].buttons != 0 {
		t.Fatalf("wheel sequence: %+v", q)
	}
	for _, ev := range q {
		if ev.pos != pos {
			t.Fatalf("wrong display position: %+v", ev)
		}
	}
}
