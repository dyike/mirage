package session

import (
	"image"
	"sync"
	"testing"

	"github.com/dyike/mirage/internal/rfb"
)

func TestInputQueuePreservesKeysAndCoalescesMotion(t *testing.T) {
	sender := &Input{}
	sender.cond = sync.NewCond(&sender.mu)
	sender.Pointer(0, image.Pt(10, 20), true)
	sender.Pointer(0, image.Pt(30, 40), true)
	sender.Key('a', true)
	sender.Pointer(0, image.Pt(50, 60), true)
	sender.Key('a', false)
	sender.CutText("synthetic clipboard")
	if len(sender.q) != 5 || sender.q[0].pos != image.Pt(30, 40) || !sender.q[1].isKey || !sender.q[1].down || sender.q[3].down || !sender.q[4].isText {
		t.Fatalf("input ordering or coalescing changed: %+v", sender.q)
	}
}

func TestInputQueueCoalescesScrollWithoutCrossingKeyEvents(t *testing.T) {
	sender := &Input{}
	sender.cond = sync.NewCond(&sender.mu)
	sender.Scroll(image.Pt(10, 20), 1.5, -2)
	sender.Scroll(image.Pt(30, 40), 2.5, -3)
	sender.Key(rfb.XKShiftL, true)
	sender.Scroll(image.Pt(50, 60), 4, 5)
	if len(sender.q) != 3 || sender.q[0].deltaX != 4 || sender.q[0].deltaY != -5 || sender.q[0].pos != image.Pt(30, 40) || sender.q[2].deltaY != 5 {
		t.Fatalf("scroll coalescing changed: %+v", sender.q)
	}
	sender.Close()
	if !sender.done {
		t.Fatal("closing input did not stop the sender")
	}
}

func TestTextCommitQueueOwnsKeysAndPreservesEventBoundaries(t *testing.T) {
	s := &Input{}
	s.cond = sync.NewCond(&s.mu)
	s.Pointer(0, image.Pt(1, 2), true)
	keys := []rfb.Key{{Keysym: rfb.XKShiftL, Down: true}, {Keysym: 'A', Down: true}, {Keysym: 'A'}, {Keysym: rfb.XKShiftL}}
	s.Keys(keys)
	s.CutText("clipboard")
	s.Key('b', true)
	keys[1].Keysym = 'x'
	if len(s.q) != 7 || !s.q[0].move || s.q[2].sym != 'A' || !s.q[2].down || s.q[3].down || !s.q[5].isText || s.q[6].sym != 'b' {
		t.Fatalf("text commit changed ownership or event order: %+v", s.q)
	}
	s.Close()
	s.Key('z', true)
	s.Keys(keys)
	if len(s.q) != 7 {
		t.Fatal("closed input kept accumulating unsendable keys")
	}
}
