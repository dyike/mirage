package session

import "testing"

type presentationTestRemote struct {
	testRemote
	submitted uint64
	received  []uint64
}

func (r *presentationTestRemote) SubmittedFrames() uint64    { return r.submitted }
func (r *presentationTestRemote) FramesPresented(seq uint64) { r.received = append(r.received, seq) }

func TestPresentationOptionalProtocolInterface(t *testing.T) {
	plain := &Client{client: &testRemote{}}
	if seq, ok := plain.PresentationSeq(); ok || seq != 0 {
		t.Fatal("non-participating protocol enabled presentation tracking")
	}
	plain.FramesPresented(9)
	remote := &presentationTestRemote{submitted: 7}
	client := &Client{client: remote}
	if seq, ok := client.PresentationSeq(); !ok || seq != 7 {
		t.Fatal("protocol submission count was not exposed")
	}
	client.FramesPresented(3)
	client.FramesPresented(7)
	if len(remote.received) != 2 || remote.received[0] != 3 || remote.received[1] != 7 {
		t.Fatal("presentation watermark not forwarded")
	}
}
