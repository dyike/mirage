package session

import (
	"errors"
	"image"
	"testing"
	"time"
)

// This target deliberately has no RFB client or transport. A new protocol
// only needs to implement the session and input interfaces.
type testRemote struct {
	events    chan inputEvent
	err       error
	scale     float64
	display   uint32
	closed    bool
	refreshed bool
}

func (r *testRemote) KeyEvent(sym uint32, down bool) error {
	r.events <- inputEvent{isKey: true, sym: sym, down: down}
	return nil
}
func (r *testRemote) PointerEvent(buttons uint8, x, y int) error {
	r.events <- inputEvent{buttons: buttons, pos: image.Pt(x, y)}
	return nil
}
func (r *testRemote) Scroll(x, y int, dx, dy float64) error {
	r.events <- inputEvent{isScroll: true, pos: image.Pt(x, y), deltaX: float32(dx), deltaY: float32(dy)}
	return nil
}
func (r *testRemote) CutText(text string) error {
	r.events <- inputEvent{isText: true, text: text}
	return nil
}
func (*testRemote) SmoothScroll() bool   { return true }
func (r *testRemote) Run() error         { return r.err }
func (r *testRemote) Close() error       { r.closed = true; return r.err }
func (r *testRemote) Refresh() error     { r.refreshed = true; return r.err }
func (*testRemote) ReceivedBytes() int64 { return 1234 }
func (r *testRemote) SetServerScale(scale float64) error {
	r.scale = scale
	return r.err
}
func (r *testRemote) SelectDisplay(id uint32) error {
	r.display = id
	return r.err
}

func TestProtocolIndependentSession(t *testing.T) {
	target := &testRemote{events: make(chan inputEvent, 5), err: errors.New("protocol disconnected")}
	client := &Client{client: target, Input: newInput(target)}
	defer client.Close()
	if !client.Input.SmoothScroll() || client.ReceivedBytes() != 1234 {
		t.Fatal("protocol capabilities or statistics were lost")
	}
	client.Input.Key('a', true)
	client.Input.Pointer(1, image.Pt(10, 20), false)
	client.Input.Scroll(image.Pt(30, 40), 1.5, -2.5)
	client.Input.CutText("text")
	client.Input.Key('a', false)
	want := []inputEvent{
		{isKey: true, sym: 'a', down: true},
		{buttons: 1, pos: image.Pt(10, 20)},
		{isScroll: true, pos: image.Pt(30, 40), deltaX: 1.5, deltaY: -2.5},
		{isText: true, text: "text"},
		{isKey: true, sym: 'a'},
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for i, event := range want {
		select {
		case got := <-target.events:
			if got != event {
				t.Fatalf("event %d = %+v, want %+v", i, got, event)
			}
		case <-timer.C:
			t.Fatalf("event %d did not reach the protocol", i)
		}
	}
	if err := client.Refresh(); err != target.err || !target.refreshed {
		t.Fatal("refresh did not reach the protocol")
	}
	if err := client.SetServerScale(0.5); err != target.err || target.scale != 0.5 {
		t.Fatal("scale did not reach the protocol")
	}
	if err := client.SelectDisplay(42); err != target.err || target.display != 42 {
		t.Fatal("display selection did not reach the protocol")
	}
	if err := client.Run(); err != target.err {
		t.Fatal("protocol disconnect error was lost")
	}
	client.Input.mu.Lock()
	stopped := client.Input.done
	client.Input.mu.Unlock()
	if !stopped {
		t.Fatal("protocol disconnect did not stop the input queue")
	}
	if err := client.Close(); err != target.err || !target.closed {
		t.Fatal("close did not reach the protocol")
	}
}
