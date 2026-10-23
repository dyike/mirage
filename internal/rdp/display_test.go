package rdp

import (
	"bytes"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"testing"
)

func displayCapsPDU(monitors, a, b uint32) []byte {
	return gfxDwords(displayCaps, 20, monitors, a, b)
}

func TestDisplayLayoutWire(t *testing.T) {
	if l := normalizeDisplay(2389, 100, 50); l != (displayLayout{2388, 200, 100}) {
		t.Fatal(l)
	}
	if l := normalizeDisplay(9000, 9000, 900); l != (displayLayout{8192, 8192, 500}) {
		t.Fatal(l)
	}
	want := gfxDwords(2, 56, 40, 1, 1, 0, 0, 1600, 1000, 1600*2540/(96*150), 1000*2540/(96*150), 0, 150, 100)
	if got := appendMonitorLayout(nil, displayLayout{1600, 1000, 150}); !bytes.Equal(got, want) {
		t.Fatalf("layout %x, want %x", got, want)
	}
	if area, ok, err := parseDisplayCaps(displayCapsPDU(16, 3840, 2160)); err != nil || !ok || area != 3840*2160 {
		t.Fatal(area, ok, err)
	}
	if _, ok, err := parseDisplayCaps(gfxDwords(9, 12, 0)); err != nil || ok {
		t.Fatal("unknown PDU type must be ignored", ok, err)
	}
	for _, bad := range [][]byte{nil, gfxDwords(5, 24, 1, 1, 1), gfxDwords(5, 16, 1, 1), displayCapsPDU(0, 1, 1)} {
		if _, _, err := parseDisplayCaps(bad); err == nil {
			t.Fatalf("accepted %x", bad)
		}
	}
}

func TestDVCDisplayChannel(t *testing.T) {
	d := dvcManager{limit: 1 << 20}
	if _, err := d.accept([]byte{0x50, 0, 2, 0, 0, 0, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	e, err := d.accept(append([]byte{0x10, 9}, append([]byte(displayChannelName), 0)...))
	if err != nil || e.kind != dvcDisplayOpened || e.id != 9 || !bytes.Equal(e.response, []byte{0x10, 9, 0, 0, 0, 0}) {
		t.Fatal(e, err)
	}
	if _, err = d.accept(append([]byte{0x10, 9}, append([]byte(gfxChannelName), 0)...)); err == nil {
		t.Fatal("reused an open channel ID")
	}
	caps := displayCapsPDU(1, 8192, 8192)
	if e, err = d.accept(append([]byte{0x30, 9}, caps...)); err != nil || e.kind != dvcDisplayMessage || !bytes.Equal(e.data, caps) {
		t.Fatal(e, err)
	}
	// A fragmented message is reassembled on the display stream only.
	if e, err = d.accept(append([]byte{0x20, 9, 20}, caps[:12]...)); err != nil || e.kind != 0 {
		t.Fatal(e, err)
	}
	if e, err = d.accept(append([]byte{0x30, 9}, caps[12:]...)); err != nil || e.kind != dvcDisplayMessage || !bytes.Equal(e.data, caps) {
		t.Fatal(e, err)
	}
	if _, err = d.accept([]byte{0x24, 9, 0x00, 0x08, 1}); err == nil {
		t.Fatal("accepted an oversized display message")
	}
	if e, err = d.accept([]byte{0x40, 9}); err != nil || e.kind != dvcDisplayClosed || d.display.open {
		t.Fatal(e, err)
	}
	if _, err = d.accept(append([]byte{0x30, 9}, caps...)); err == nil {
		t.Fatal("data after close")
	}
}

func TestRunDisplayControlResize(t *testing.T) {
	channels := mcsChannels{user: 1007, io: 1003, drdynvc: 1004}
	opened, resized := make(chan struct{}), make(chan error, 1)
	var c *Client
	tr := scriptedTransport(t, func(conn *tls.Conn) error {
		r := &packetReader{r: conn}
		if err := peerSendDVC(conn, []byte{0x50, 0, 1, 0}); err != nil {
			return err
		}
		if response, err := peerReadDVC(r); err != nil || !bytes.Equal(response, []byte{0x50, 0, 1, 0}) {
			return fmt.Errorf("DVC capabilities: %x %v", response, err)
		}
		if err := peerSendDVC(conn, append([]byte{0x10, 9}, append([]byte(displayChannelName), 0)...)); err != nil {
			return err
		}
		if response, err := peerReadDVC(r); err != nil || !bytes.Equal(response, []byte{0x10, 9, 0, 0, 0, 0}) {
			return fmt.Errorf("CREATE response: %x %v", response, err)
		}
		opened <- struct{}{}
		if err := <-resized; !errors.Is(err, ErrDisplayUnavailable) {
			return fmt.Errorf("resize before caps: %v", err)
		}
		if err := peerSendDVC(conn, append([]byte{0x30, 9}, displayCapsPDU(1, 8192, 8192)...)); err != nil {
			return err
		}
		layout, err := peerReadDVC(r)
		if want := append([]byte{0x30, 9}, appendMonitorLayout(nil, displayLayout{1668, 2388, 200})...); err != nil || !bytes.Equal(layout, want) {
			return fmt.Errorf("MONITOR_LAYOUT %x, want %x: %v", layout, want, err)
		}
		// A repeated size is not requested again.
		if err := c.Resize(1668, 2388, 200); err != nil {
			return err
		}
		return peerWriteData(conn, 1003, appendShareData(nil, 1, 1002, 0x2f, gfxDwords(5)))
	})
	c = newClient(tr, Config{DesktopScale: 100}, channels, &activation{demand: demandActive{shareID: 1, size: image.Pt(1280, 720), inputFlags: 0x13d}})
	defer c.Close()
	if err := c.classic.resize(1280, 720); err != nil {
		t.Fatal(err)
	}
	go func() {
		<-opened
		resized <- c.Resize(1668, 2388, 200)
	}()
	var server *ServerError
	if err := c.Run(); !errors.As(err, &server) || server.Code != 5 {
		t.Fatal(err)
	}
	if c.display.sent != (displayLayout{1668, 2388, 200}) || c.display.pending {
		t.Fatal(c.display.sent, c.display.pending)
	}
}

// The connection already requested its size; a nil transport would panic
// if Resize tried to send it again.
func TestDisplayResizeSkipsConnectionSize(t *testing.T) {
	c := &Client{}
	c.display.open, c.display.ready = true, true
	c.display.sent = normalizeDisplay(1280, 720, 100)
	if err := c.Resize(1281, 720, 100); err != nil || c.display.pending {
		t.Fatal(err, c.display.pending)
	}
}

func TestDisplayResizeRejectsAreaBeyondCaps(t *testing.T) {
	c := &Client{}
	c.display.open, c.display.ready, c.display.maxArea = true, true, 1920*1080
	err := c.Resize(3840, 2160, 200)
	var protocol *ProtocolError
	if !errors.As(err, &protocol) {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint32(appendMonitorLayout(nil, normalizeDisplay(1920, 1080, 100))[28:]) != 1920 {
		t.Fatal("width field")
	}
}
