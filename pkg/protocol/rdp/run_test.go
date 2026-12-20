package rdp

import (
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"net"
	"testing"
	"time"

	"github.com/dyike/mirage/pkg/media/frame"
)

func peerReadDVC(r *packetReader) ([]byte, error) {
	m, err := peerReadData(r)
	if err != nil {
		return nil, err
	}
	if m.channel != 1004 || len(m.payload) < 8 || binary.LittleEndian.Uint32(m.payload) != uint32(len(m.payload)-8) || binary.LittleEndian.Uint32(m.payload[4:]) != 3 {
		return nil, fmt.Errorf("unexpected DVC envelope %x", m.payload)
	}
	return bytes.Clone(m.payload[8:]), nil
}

func peerSendDVC(conn *tls.Conn, b []byte) error {
	return peerWriteData(conn, 1004, channelPacket(uint32(len(b)), 3, b))
}

func peerOpenGFX(conn *tls.Conn, r *packetReader, id byte) error {
	if err := peerSendDVC(conn, append([]byte{0x10, id}, append([]byte(gfxChannelName), 0)...)); err != nil {
		return err
	}
	response, err := peerReadDVC(r)
	if err != nil || !bytes.Equal(response, []byte{0x10, id, 0, 0, 0, 0}) {
		return fmt.Errorf("CREATE response: %x, %v", response, err)
	}
	caps, err := peerReadDVC(r)
	if err != nil || !bytes.Equal(caps, append([]byte{0x30, id}, appendGFXCapabilities(nil, false)...)) {
		return fmt.Errorf("GFX capabilities: %x, %v", caps, err)
	}
	return nil
}

func TestRunTLSGFXInputACKCloseAndChannelReuse(t *testing.T) {
	channels := mcsChannels{user: 1007, io: 1003, drdynvc: 1004, message: 1005}
	tr := scriptedTransport(t, func(conn *tls.Conn) error {
		r := &packetReader{r: conn}
		p, err := r.next()
		if err != nil || !p.fastPath || !bytes.Equal(p.raw, []byte{4, 5, 0x80, 0x2d, 0x4e}) {
			return fmt.Errorf("Unicode input: %x %v", p.raw, err)
		}
		if err := peerWriteData(conn, 1005, unhex("00100000060034120110")); err != nil {
			return err
		}
		m, err := peerReadData(r)
		if err != nil || m.channel != 1005 || !bytes.Equal(m.payload, unhex("00200000060134120000")) {
			return fmt.Errorf("runtime RTT response %x, %v", m.payload, err)
		}
		if err = peerSendDVC(conn, []byte{0x50, 0, 1, 0}); err != nil {
			return err
		}
		response, err := peerReadDVC(r)
		if err != nil || !bytes.Equal(response, []byte{0x50, 0, 1, 0}) {
			return fmt.Errorf("DVC capabilities: %x %v", response, err)
		}
		for id := uint32(1); id <= 2; id++ {
			if err = peerOpenGFX(conn, r, 7); err != nil {
				return err
			}
			plain := gfxBlock(gfxConfirm(), gfxReset(4, 4), gfxCreate(1, 4, 4), gfxMap(1, 0, 0), gfxStart(id), gfxFill(1, 0xff112233, image.Rect(0, 0, 4, 4)), gfxEnd(id))
			if err = peerSendDVC(conn, append([]byte{0x30, 7, 0xe0, 4}, plain...)); err != nil {
				return err
			}
			ack, err := peerReadDVC(r)
			if err != nil || !bytes.Equal(ack, append([]byte{0x30, 7}, appendFrameAcknowledgement(nil, id, 1, 0)...)) {
				return fmt.Errorf("GFX ACK: %x %v", ack, err)
			}
			if err = peerSendDVC(conn, []byte{0x40, 7}); err != nil {
				return err
			}
			response, err = peerReadDVC(r)
			if err != nil || !bytes.Equal(response, []byte{0x40, 7}) {
				return fmt.Errorf("DVC CLOSE: %x %v", response, err)
			}
		}
		return peerWriteData(conn, 1003, appendShareData(nil, 0x11223344, 1002, 0x2f, gfxDwords(5)))
	})
	updates := 0
	c := newClient(tr, Config{MaxPendingFrames: 3, OnUpdate: func(fb *frame.Framebuffer, _ []image.Rectangle) {
		updates++
		if !bytes.Equal(fb.Pix[:4], []byte{0x11, 0x22, 0x33, 255}) {
			t.Error(fb.Pix[:4])
		}
	}}, channels, &activation{demand: demandActive{shareID: 0x11223344, size: image.Pt(4, 4), inputFlags: 0x13d}})
	defer c.Close()
	if err := c.classic.resize(4, 4); err != nil {
		t.Fatal(err)
	}
	if err := c.KeyEvent(0x1004e2d, true); err != nil {
		t.Fatal(err)
	}
	err := c.Run()
	var server *ServerError
	if !errors.As(err, &server) || server.Code != 5 {
		t.Fatal("ERRINFO lost", err)
	}
	if updates != 2 || c.SubmittedFrames() != 2 || c.ReceivedBytes() == 0 || !c.gfx.closed {
		t.Fatal(updates, c.FrameStats(), c.ReceivedBytes(), c.gfx.closed)
	}
	if err = c.Run(); !errors.Is(err, net.ErrClosed) {
		t.Fatal("second Run", err)
	}
	if err = c.KeyEvent('a', true); !errors.Is(err, errNotActive) {
		t.Fatal("input after close", err)
	}
}

func TestRunCloseUnblocksReaderAndBeforeRun(t *testing.T) {
	for _, run := range []bool{false, true} {
		tr := scriptedTransport(t, func(conn *tls.Conn) error {
			var b [1]byte
			_, err := conn.Read(b[:])
			if err == nil {
				return fmt.Errorf("unexpected input")
			}
			return nil
		})
		c := newClient(tr, Config{}, mcsChannels{}, &activation{})
		done := make(chan error, 1)
		if run {
			go func() { done <- c.Run() }()
		}
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		if run {
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("Close blocked Run")
			}
		}
		c.mu.Lock()
		closed := c.gfx.closed
		c.mu.Unlock()
		if !closed {
			t.Fatal("graphics leaked")
		}
	}
}

func TestRunSuspendsDVCControlWithoutBlockingReader(t *testing.T) {
	tr := scriptedTransport(t, func(conn *tls.Conn) error {
		r := &packetReader{r: conn}
		if err := peerWriteData(conn, 1004, channelPacket(0, 0x20, nil)); err != nil {
			return err
		}
		if err := peerSendDVC(conn, []byte{0x50, 0, 1, 0}); err != nil {
			return err
		}
		if err := peerSendDVC(conn, append([]byte{0x10, 7}, append([]byte(gfxChannelName), 0)...)); err != nil {
			return err
		}
		if err := peerWriteData(conn, 1004, channelPacket(0, 0x40, nil)); err != nil {
			return err
		}
		for _, want := range [][]byte{{0x50, 0, 1, 0}, {0x10, 7, 0, 0, 0, 0}, append([]byte{0x30, 7}, appendGFXCapabilities(nil, false)...)} {
			got, err := peerReadDVC(r)
			if err != nil || !bytes.Equal(got, want) {
				return fmt.Errorf("resumed DVC: %x want %x, %v", got, want, err)
			}
		}
		return peerWriteData(conn, 1003, appendShareData(nil, 1, 1002, 0x2f, gfxDwords(5)))
	})
	c := newClient(tr, Config{}, mcsChannels{user: 1007, io: 1003, drdynvc: 1004}, &activation{demand: demandActive{shareID: 1}})
	defer c.Close()
	var server *ServerError
	if err := c.Run(); !errors.As(err, &server) || server.Code != 5 {
		t.Fatal(err)
	}
}

func TestRunInformationalPDUsAndMonitorLayout(t *testing.T) {
	c := newClient(nil, Config{}, mcsChannels{}, &activation{demand: demandActive{shareID: 1}})
	defer c.Close()
	for _, tt := range []struct {
		typ  byte
		body []byte
	}{{0x22, make([]byte, 8)}, {0x25, nil}, {0x29, make([]byte, 4)}, {0x2d, make([]byte, 10)}, {0x36, make([]byte, 4)}, {0x37, gfxDwords(1, 0, 0, 1279, 719, 1)}, {0x26, gfxDwords(2)}} {
		if err := c.share(appendShareData(nil, 1, 1002, tt.typ, tt.body)); err != nil {
			t.Fatal(tt.typ, err)
		}
		if len(tt.body) > 0 && c.share(appendShareData(nil, 1, 1002, tt.typ, tt.body[:len(tt.body)-1])) == nil {
			t.Fatal("truncated informational PDU", tt.typ)
		}
	}
	for _, body := range [][]byte{gfxDwords(1, 0, 0, 1279, 719, 0), gfxDwords(1, 1, 0, 1279, 719, 1), gfxDwords(17), gfxDwords(1, 2, 0, 1, 719, 1)} {
		if monitorLayout(body) == nil {
			t.Fatal("invalid monitor layout")
		}
	}
}

func TestPauseSuppressesOutputAndResumesAtCurrentSize(t *testing.T) {
	channels := mcsChannels{user: 1007, io: 1003}
	received := make(chan struct{}, 2)
	tr := scriptedTransport(t, func(conn *tls.Conn) error {
		r := &packetReader{r: conn}
		for _, body := range [][]byte{make([]byte, 4), unhex("0100000000000000ff03ff02")} {
			packet, err := peerReadData(r)
			if err != nil {
				return err
			}
			want := appendShareData(nil, 42, channels.user, 0x23, body)
			if packet.channel != channels.io || !bytes.Equal(packet.payload, want) {
				return fmt.Errorf("output packet %x, want %x", packet.payload, want)
			}
			received <- struct{}{}
		}
		return nil
	})
	c := newClient(tr, Config{}, channels, &activation{demand: demandActive{shareID: 42, size: image.Pt(640, 480), suppressOutput: true}})
	defer c.Close()
	for _, pause := range []bool{true, false} {
		c.SetPaused(pause)
		c.SetPaused(pause)
		select {
		case <-received:
		case <-time.After(2 * time.Second):
			t.Fatal("missing output change", pause)
		}
		c.cfg.OnResize(1024, 768)
	}
}
