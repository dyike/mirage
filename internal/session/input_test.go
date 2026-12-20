package session

import (
	"image"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/dyike/mirage/pkg/clip"
	"github.com/dyike/mirage/pkg/protocol/rdp"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func TestSlowClipboardDoesNotBlockMouseOrTyping(t *testing.T) {
	for _, operation := range []string{"read", "write"} {
		t.Run(operation, func(t *testing.T) {
			remote := &clipboardRemote{enabled: true, testRemote: testRemote{events: make(chan inputEvent, 8)}}
			s := &Input{c: remote}
			s.cond = sync.NewCond(&s.mu)
			entered, release := make(chan struct{}), make(chan struct{})
			s.clipboard.read = func() (clip.Content, error) {
				if operation == "read" {
					close(entered)
					<-release
				}
				return clip.Content{}, clip.ErrEmpty
			}
			s.clipboard.write = func(clip.Content) error {
				close(entered)
				<-release
				return nil
			}
			done := make(chan struct{})
			go func() { defer close(done); s.run() }()
			defer func() { s.Close(); close(release); <-done }()
			if operation == "read" {
				s.SyncClipboard()
			} else {
				s.RemoteClipboard(clip.Content{MIME: clip.Text, Data: []byte("remote copy")})
			}
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("clipboard operation did not start")
			}
			s.Pointer(1, image.Pt(12, 34), false)
			s.Pointer(1, image.Pt(56, 78), true)
			s.Pointer(0, image.Pt(56, 78), false)
			s.Key('a', true)
			s.Key('a', false)
			for i := range 5 {
				select {
				case event := <-remote.events:
					if i == 0 && event.buttons != 1 || i == 1 && event.pos != image.Pt(56, 78) || i == 2 && event.buttons != 0 || i >= 3 && (!event.isKey || event.sym != 'a') {
						t.Fatalf("input order changed at %d: %+v", i, event)
					}
				case <-time.After(time.Second):
					t.Fatalf("%s blocked input event %d", operation, i)
				}
			}
		})
	}
}

type unavailableClipboardRemote struct{ testRemote }

func (*unavailableClipboardRemote) CutText(string) error { return rdp.ErrClipboardUnavailable }

func TestUnavailableClipboardDoesNotDiscardFollowingMouseClick(t *testing.T) {
	target := &unavailableClipboardRemote{testRemote{events: make(chan inputEvent, 2)}}
	s := &Input{c: target}
	s.cond = sync.NewCond(&s.mu)
	// Focus can request the Android clipboard before RDP has finished
	// negotiating cliprdr. Queue the focus clipboard and click in one batch.
	s.CutText("synthetic local clipboard")
	s.Pointer(1, image.Pt(12, 34), false)
	s.Pointer(0, image.Pt(12, 34), false)
	done := make(chan struct{})
	go func() { defer close(done); s.run() }()
	defer func() { s.Close(); <-done }()
	for _, buttons := range []uint8{1, 0} {
		select {
		case event := <-target.events:
			if event.buttons != buttons || event.pos != image.Pt(12, 34) {
				t.Fatalf("click changed after clipboard rejection: %+v", event)
			}
		case <-time.After(time.Second):
			t.Fatal("clipboard rejection silently discarded the mouse click")
		}
	}
}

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

func TestEditRevision(t *testing.T) {
	s := &Input{}
	s.cond = sync.NewCond(&s.mu)
	s.Pointer(0, image.Pt(4, 6), true)
	s.SyncClipboard()
	if s.EditRevision() != 0 {
		t.Fatal("hover or clipboard invalidated edit")
	}
	for _, change := range []func(){
		func() { s.Pointer(1, image.Pt(1, 2), false) },
		func() { s.Key('x', true) },
		func() { s.Keys([]rfb.Key{{Keysym: 'x'}}) },
		func() { s.PasteText(t.Context(), "hello", func(error) {}) },
		func() { s.Scroll(image.Point{}, 1, 1) },
	} {
		before := s.EditRevision()
		change()
		if s.EditRevision() == before {
			t.Fatal("edit revision didn't change")
		}
	}
}

type blockingWriter struct {
	testRemote
	release chan struct{}
	err     error
}

func (b *blockingWriter) KeyEvent(uint32, bool) error { <-b.release; return b.err }

func TestWrittenWaitsForProtocol(t *testing.T) {
	for _, err := range []error{nil, io.ErrClosedPipe} {
		target := &blockingWriter{release: make(chan struct{}), err: err}
		in := newInput(target)
		in.Key('a', true)
		done := in.Written()
		select {
		case <-done:
			t.Fatal("acknowledged before protocol write")
		default:
		}
		close(target.release)
		select {
		case ok := <-done:
			if ok != (err == nil) {
				t.Fatal(ok, err)
			}
		case <-time.After(time.Second):
			t.Fatal("no acknowledgement")
		}
		in.Close()
	}
}
