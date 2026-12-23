package rfb

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"errors"
	"image"
	"io"
	"math"
	"testing"
)

func adaptiveAppleClient() (*Client, *keyWriteConn) {
	conn := &keyWriteConn{}
	c := &Client{conn: conn, apple: true, appleExt: true, cfg: Config{DynamicResolution: true, Network: NetworkLocal}}
	c.appleCmds[msgAppleDisplayConfiguration/8] |= 0x80 >> (msgAppleDisplayConfiguration % 8)
	return c, conn
}

func checkAppleDesktopPacket(t *testing.T, b []byte, pixels, points image.Point) {
	t.Helper()
	if len(b) != 196 || b[0] != 0x1d || be.Uint16(b[2:]) != 192 || be.Uint16(b[6:]) != 1 {
		t.Fatalf("invalid display configuration header: %x", b)
	}
	d := b[12:]
	if be.Uint16(d) != 184 || be.Uint32(d[122:]) != 1 || be.Uint16(d[154:]) != 1 {
		t.Fatal("configuration must contain one dynamic display with one mode")
	}
	m := d[156:]
	gotPixels := image.Pt(int(be.Uint32(m)), int(be.Uint32(m[4:])))
	gotPoints := image.Pt(int(be.Uint32(m[8:])), int(be.Uint32(m[12:])))
	if gotPixels != pixels || gotPoints != points || math.Float64frombits(be.Uint64(m[16:])) != 60 || be.Uint32(m[24:]) != 0 {
		t.Fatalf("mode: pixels=%v points=%v; want %v %v at 60 Hz SDR", gotPixels, gotPoints, pixels, points)
	}
}

func TestAppleAdaptiveDesktopStartupAndRotation(t *testing.T) {
	c, conn := adaptiveAppleClient()
	c.cfg.DesktopSize, c.cfg.DesktopScale = image.Pt(2388, 1668), 200
	c.sealer = newRecordSealer(recordKeys{})
	// The window rotated while the handshake was still in progress.
	if err := c.Resize(1669, 2389, 200); err != nil || conn.Len() != 0 {
		t.Fatal("resize escaped before encrypted startup", err)
	}
	if err := c.appleFirstMessages(); err != nil {
		t.Fatal(err)
	}
	r := newRecordReader(bytes.NewReader(bytes.Clone(conn.Bytes())), recordKeys{})
	format := make([]byte, 20)
	if _, err := io.ReadFull(r, format); err != nil || format[0] != 0 {
		t.Fatal("missing pixel format before configuration", err)
	}
	b := make([]byte, 196)
	if _, err := io.ReadFull(r, b); err != nil {
		t.Fatal(err)
	}
	checkAppleDesktopPacket(t, b, image.Pt(1668, 2388), image.Pt(834, 1194))
	encodings := make([]byte, 4)
	if _, err := io.ReadFull(r, encodings); err != nil || encodings[0] != 2 {
		t.Fatal("display configuration must precede encoding negotiation", err)
	}
	writes := conn.writes
	if err := c.Resize(1668, 2388, 200); err != nil || conn.writes != writes {
		t.Fatal("duplicate mode sent", err)
	}
	if err := c.Resize(2388, 1668, 200); err != nil || conn.writes != writes+1 {
		t.Fatal("rotation did not request a new mode", err)
	}
}

func TestAppleAdaptiveDesktopCapabilitiesAndOptOut(t *testing.T) {
	for _, tc := range []string{"disabled", "unsupported", "standard VNC", "tiny viewport"} {
		t.Run(tc, func(t *testing.T) {
			c, conn := adaptiveAppleClient()
			c.cfg.DesktopSize, c.cfg.DesktopScale = image.Pt(1280, 800), 100
			switch tc {
			case "disabled":
				c.cfg.DynamicResolution = false
			case "unsupported":
				c.appleCmds = [16]byte{}
			case "standard VNC":
				c.apple = false
			case "tiny viewport":
				c.cfg.DesktopSize = image.Pt(100, 100)
			}
			if err := c.startAppleDesktop(); err != nil {
				t.Fatal(err)
			}
			if err := c.Resize(c.cfg.DesktopSize.X, c.cfg.DesktopSize.Y, 100); err != nil || conn.Len() != 0 {
				t.Fatal("sent an unsupported display configuration", err)
			}
		})
	}
}

func TestAppleAdaptiveDesktopWaitsForMediaAnswer(t *testing.T) {
	c, conn := adaptiveAppleClient()
	c.appleDesktopReady = true
	m := &mediaState{offer: &mediaOffer{fps60: true}}
	c.media.Store(m)
	for _, size := range []image.Point{image.Pt(1920, 1080), image.Pt(1080, 1920)} {
		if err := c.Resize(size.X, size.Y, 200); err != nil {
			t.Fatal(err)
		}
	}
	if conn.Len() != 0 {
		t.Fatal("reconfigured during media negotiation")
	}
	// A malformed answer must not release the queued display change.
	c.r = bufio.NewReader(bytes.NewReader([]byte{0, 8, 0, 2, 0, 0, 0, 0, 0, 0}))
	if err := c.mediaReply(); err != nil || conn.Len() != 0 {
		t.Fatal("invalid media answer released a display change", err)
	}
	var video pbuf
	video.uint(4, 1920)
	video.uint(5, 1080)
	var blob pbuf
	blob.bytes(5, video)
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	z.Write(blob)
	z.Close()
	body := make([]byte, 18)
	be.PutUint16(body, 2)
	be.PutUint16(body[10:], uint16(compressed.Len()))
	body = append(body, compressed.Bytes()...)
	c.r = bufio.NewReader(bytes.NewReader(append(u16(len(body)), body...)))
	if err := c.mediaReply(); err != nil {
		t.Fatal(err)
	}
	checkAppleDesktopPacket(t, conn.Bytes(), image.Pt(1080, 1920), image.Pt(540, 960))
	if m.ready.Load() {
		t.Fatal("display change must wait for the restarted media stream")
	}
	conn.Reset()
	if err := c.Resize(1600, 1000, 100); err != nil {
		t.Fatal(err)
	}
	if conn.Len() != 0 {
		t.Fatal("second display change overtook media restart")
	}
	m.ready.Store(true)
	m.restarting.Store(true)
	if err := c.flushAppleDesktop(); err != nil {
		t.Fatal(err)
	}
	if conn.Len() != 0 {
		t.Fatal("display change overtook the outgoing restart offer")
	}
	m.restarting.Store(false)
	if err := c.flushAppleDesktop(); err != nil {
		t.Fatal(err)
	}
	checkAppleDesktopPacket(t, conn.Bytes(), image.Pt(1600, 1000), image.Pt(1600, 1000))
}

func TestAppleAdaptiveDesktopInitialViewport(t *testing.T) {
	c, conn := adaptiveAppleClient()
	c.cfg.DesktopSize, c.cfg.DesktopScale = image.Pt(2560, 1600), 200
	if err := c.startAppleDesktop(); err != nil {
		t.Fatal(err)
	}
	checkAppleDesktopPacket(t, conn.Bytes(), image.Pt(2560, 1600), image.Pt(1280, 800))
	conn.Reset()
	// Moving to a 1x screen with the same backing size changes logical size.
	if err := c.Resize(2560, 1600, 100); err != nil {
		t.Fatal(err)
	}
	checkAppleDesktopPacket(t, conn.Bytes(), image.Pt(2560, 1600), image.Pt(2560, 1600))
}

func TestAppleAdaptiveDesktopFractionalScale(t *testing.T) {
	for _, tc := range []struct {
		name           string
		view           image.Point
		scale          uint32
		pixels, points image.Point
	}{
		{"4K at 160%", image.Pt(3840, 2098), 160, image.Pt(3840, 2098), image.Pt(2400, 1311)},
		{"narrow window at 160%", image.Pt(960, 1922), 160, image.Pt(960, 1922), image.Pt(600, 1201)},
		{"4K at 150%", image.Pt(3840, 2160), 150, image.Pt(3840, 2160), image.Pt(2560, 1440)},
		{"4K at 175%", image.Pt(3840, 2160), 175, image.Pt(3840, 2160), image.Pt(2194, 1234)},
		{"1080p at 125%", image.Pt(1920, 1080), 125, image.Pt(1920, 1080), image.Pt(1536, 864)},
		{"odd dimensions at 160% round pixels even", image.Pt(3841, 2099), 160, image.Pt(3840, 2098), image.Pt(2400, 1311)},
		{"0 defaults to 1x", image.Pt(1600, 1000), 0, image.Pt(1600, 1000), image.Pt(1600, 1000)},
		{"3x keeps 2x backing pixels", image.Pt(1206, 2622), 300, image.Pt(1206, 2622), image.Pt(603, 1311)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, conn := adaptiveAppleClient()
			c.cfg.DesktopSize, c.cfg.DesktopScale = tc.view, tc.scale
			if err := c.startAppleDesktop(); err != nil {
				t.Fatal(err)
			}
			checkAppleDesktopPacket(t, conn.Bytes(), tc.pixels, tc.points)
		})
	}
}

type desktopFailConn struct {
	*keyWriteConn
	fail bool
}

func (c *desktopFailConn) Write(b []byte) (int, error) {
	if c.fail {
		return 0, io.ErrClosedPipe
	}
	return c.keyWriteConn.Write(b)
}

func TestAdaptiveDesktopRetriesFailedWrite(t *testing.T) {
	for _, apple := range []bool{false, true} {
		c, wire := adaptiveAppleClient()
		c.apple, c.appleDesktopReady = apple, true
		c.dynamicResolution.Store(true)
		conn := &desktopFailConn{keyWriteConn: wire, fail: true}
		c.conn = conn
		if err := c.Resize(1600, 1000, 200); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(err)
		}
		conn.fail = false
		if err := c.Resize(1600, 1000, 200); err != nil || wire.Len() == 0 {
			t.Fatal("failed resize was marked as sent", err)
		}
	}
}

func TestDynamicDesktopCapabilityAfterLayout(t *testing.T) {
	c := &Client{conn: &keyWriteConn{}, cfg: Config{DynamicResolution: true}}
	c.fb.Resize(2, 2)
	var layouts []DesktopLayout
	c.cfg.OnDesktop = func(l DesktopLayout) { layouts = append(layouts, l) }
	b := []byte{0, 0, 2}
	b = append(b, rectHeader(image.Rect(0, 0, 2, 2), EncPseudoExtendedDesktopSize)...)
	b = append(b, 0, 0, 0, 0) // no screens
	b = append(b, rectHeader(image.Rectangle{}, EncPseudoDynamicResolution)...)
	c.r = bufio.NewReader(bytes.NewReader(b))
	if err := c.framebufferUpdate(); err != nil {
		t.Fatal(err)
	}
	if len(layouts) != 2 || !layouts[1].DynamicResolution || !c.Desktop().DynamicResolution {
		t.Fatalf("capability arriving after layout was lost: %+v", layouts)
	}
}
