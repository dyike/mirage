package rfb

import (
	"bufio"
	"bytes"
	"testing"
)

func TestMicrophoneNegotiationAndFrames(t *testing.T) {
	wire := &keyWriteConn{}
	c := &Client{conn: wire, cfg: Config{Microphone: true}}
	if c.StartMicrophone() == nil || wire.Len() != 0 {
		t.Fatal("wrote microphone data before negotiation")
	}
	announce := func(x byte) {
		rect := []byte{0, 0, 1, 0, x, 0, 0, 0, 0, 0, 0}
		c.r = bufio.NewReader(bytes.NewReader(be.AppendUint32(rect, microphoneEncoding)))
		if err := c.framebufferUpdate(); err != nil {
			t.Fatal(err)
		}
	}
	announce(0)
	pcm := bytes.Repeat([]byte{0x45, 0x23}, 320)
	if err := c.StartMicrophone(); err != nil {
		t.Fatal(err)
	}
	if err := c.SendMicrophone(pcm[:638]); err == nil {
		t.Fatal("accepted truncated frame")
	}
	if err := c.SendMicrophone(pcm); err != nil {
		t.Fatal(err)
	}
	announce(1)
	if err := c.SendMicrophone(pcm); err == nil {
		t.Fatal("ignored remote device error")
	}
	if err := c.StopMicrophone(); err != nil {
		t.Fatal(err)
	}
	want := append([]byte{247, 1, 0, 0, 247, 2, 2, 128}, pcm...)
	want = append(want, 247, 0, 0, 0)
	if !bytes.Equal(wire.Bytes(), want) {
		t.Fatal("unexpected microphone wire format")
	}
}
