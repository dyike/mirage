// Command fakevnc is a development RFB server: no authentication, Raw
// encoding, an animated square, a cursor shape and a clipboard greeting.
// It lets the client UI be exercised and profiled without a real Mac.
//
//	go run ./cmd/fakevnc -size 1440x900
//	go run . -host 127.0.0.1:5901
package main

import (
	"bufio"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"io"
	"log"
	"net"
	"slices"
	"sync"
	"time"
)

var be = binary.BigEndian

const (
	encRaw    = 0
	encCursor = -239
)

func main() {
	addr := flag.String("addr", "127.0.0.1:5901", "listen address")
	size := flag.String("size", "1440x900", "desktop size")
	fps := flag.Int("fps", 60, "animation frames per second")
	full := flag.Bool("full", false, "resend the whole screen every frame, like scrolling or video")
	flag.Parse()
	var w, h int
	if _, err := fmt.Sscanf(*size, "%dx%d", &w, &h); err != nil || w <= 0 || h <= 0 {
		log.Fatalf("bad -size %q", *size)
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("fakevnc %dx%d listening on %s", w, h, ln.Addr())
	for {
		conn, err := ln.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go func() {
			err := serve(conn, w, h, *fps, *full)
			log.Printf("%s: closed: %v", conn.RemoteAddr(), err)
			conn.Close()
		}()
	}
}

type session struct {
	conn net.Conn
	r    *bufio.Reader
	w, h int

	mu        sync.Mutex
	wantFull  bool // a non-incremental request is outstanding
	requested bool // any request is outstanding
	cursor    bool // client accepts the Cursor pseudo-encoding
	cursorDue bool
	wake      chan struct{}
}

func serve(conn net.Conn, w, h, fps int, full bool) error {
	s := &session{conn: conn, r: bufio.NewReader(conn), w: w, h: h, wake: make(chan struct{}, 1)}
	if err := s.handshake(); err != nil {
		return err
	}
	errc := make(chan error, 2)
	go func() { errc <- s.readLoop() }()
	go func() { errc <- s.writeLoop(fps, full) }()
	return <-errc
}

func (s *session) handshake() error {
	io.WriteString(s.conn, "RFB 003.008\n")
	ver := make([]byte, 12)
	if _, err := io.ReadFull(s.r, ver); err != nil {
		return err
	}
	s.conn.Write([]byte{1, 1}) // one type: None
	sec := make([]byte, 1)
	if _, err := io.ReadFull(s.r, sec); err != nil {
		return err
	}
	s.conn.Write([]byte{0, 0, 0, 0})                 // SecurityResult OK
	if _, err := io.ReadFull(s.r, sec); err != nil { // ClientInit
		return err
	}
	name := "fakevnc"
	si := make([]byte, 24, 24+len(name))
	be.PutUint16(si[0:], uint16(s.w))
	be.PutUint16(si[2:], uint16(s.h))
	// 32 bpp, depth 24, little-endian, true colour; the client overrides it.
	copy(si[4:], []byte{32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 0, 8, 16, 0, 0, 0})
	be.PutUint32(si[20:], uint32(len(name)))
	_, err := s.conn.Write(append(si, name...))
	return err
}

// readLoop handles client messages. It assumes the client asks for the
// pixel format the real client uses: 32 bpp little-endian, red lowest.
func (s *session) readLoop() error {
	for {
		t, err := s.r.ReadByte()
		if err != nil {
			return err
		}
		switch t {
		case 0: // SetPixelFormat
			if _, err := s.r.Discard(19); err != nil {
				return err
			}
		case 2: // SetEncodings
			var h [3]byte
			if _, err := io.ReadFull(s.r, h[:]); err != nil {
				return err
			}
			encs := make([]byte, 4*int(be.Uint16(h[1:])))
			if _, err := io.ReadFull(s.r, encs); err != nil {
				return err
			}
			var list []int32
			for i := 0; i < len(encs); i += 4 {
				list = append(list, int32(be.Uint32(encs[i:])))
			}
			s.mu.Lock()
			s.cursor = slices.Contains(list, encCursor)
			s.cursorDue = s.cursor
			s.mu.Unlock()
			log.Printf("encodings %v", list)
		case 3: // FramebufferUpdateRequest
			var b [9]byte
			if _, err := io.ReadFull(s.r, b[:]); err != nil {
				return err
			}
			s.mu.Lock()
			s.requested = true
			s.wantFull = s.wantFull || b[0] == 0
			s.mu.Unlock()
			select {
			case s.wake <- struct{}{}:
			default:
			}
		case 4: // KeyEvent
			var b [7]byte
			if _, err := io.ReadFull(s.r, b[:]); err != nil {
				return err
			}
			log.Printf("key %#x down=%v", be.Uint32(b[3:]), b[0] != 0)
		case 5: // PointerEvent
			var b [5]byte
			if _, err := io.ReadFull(s.r, b[:]); err != nil {
				return err
			}
			if b[0] != 0 {
				log.Printf("pointer buttons=%#x at %d,%d", b[0], be.Uint16(b[1:]), be.Uint16(b[3:]))
			}
		case 6: // ClientCutText
			var b [7]byte
			if _, err := io.ReadFull(s.r, b[:]); err != nil {
				return err
			}
			text := make([]byte, be.Uint32(b[3:]))
			if _, err := io.ReadFull(s.r, text); err != nil {
				return err
			}
			log.Printf("client clipboard %q", text)
		default:
			return fmt.Errorf("unknown client message %d", t)
		}
	}
}

// writeLoop answers requests: the whole screen when asked, otherwise the
// area the moving square covered since the last update.
func (s *session) writeLoop(fps int, alwaysFull bool) error {
	tick := time.NewTicker(time.Second / time.Duration(fps))
	defer tick.Stop()
	start := time.Now()
	var last image.Rectangle
	sentClip := false
	for {
		select {
		case <-tick.C:
		case <-s.wake:
		}
		s.mu.Lock()
		if !s.requested {
			s.mu.Unlock()
			continue
		}
		full, cursor := s.wantFull || alwaysFull, s.cursorDue
		s.requested, s.wantFull, s.cursorDue = false, false, false
		s.mu.Unlock()

		sq := square(time.Since(start), s.w, s.h)
		var rects []image.Rectangle
		if full {
			rects = append(rects, image.Rect(0, 0, s.w, s.h))
		} else if sq != last {
			rects = append(rects, sq.Union(last))
		}
		last = sq
		if len(rects) == 0 && !cursor {
			s.mu.Lock()
			s.requested = true // nothing changed: keep the request open
			s.mu.Unlock()
			continue
		}
		n := len(rects)
		if cursor {
			n++
		}
		msg := []byte{0, 0, byte(n >> 8), byte(n)}
		if cursor {
			msg = appendCursor(msg)
		}
		for _, r := range rects {
			msg = appendRaw(msg, r, sq)
		}
		if !sentClip {
			sentClip = true
			text := "hello from fakevnc"
			msg = append(msg, 3, 0, 0, 0)
			msg = be.AppendUint32(msg, uint32(len(text)))
			msg = append(msg, text...)
		}
		if _, err := s.conn.Write(msg); err != nil {
			return err
		}
	}
}

// square is the animated block's position at time t.
func square(t time.Duration, w, h int) image.Rectangle {
	const side = 120
	period := 4 * time.Second
	f := float64(t%period) / float64(period)
	x := int(f * float64(w-side))
	y := h/2 - side/2
	return image.Rect(x, y, x+side, y+side)
}

func pixel(x, y int, sq image.Rectangle) (r, g, b byte) {
	if image.Pt(x, y).In(sq) {
		return 240, 80, 40
	}
	// Background gradient with a 64px grid, so scaling artefacts and tile
	// seams are easy to spot.
	r, g, b = byte(x*255/2000), byte(y*255/1200), 160
	if x%64 == 0 || y%64 == 0 {
		r, g, b = 255, 255, 255
	}
	return
}

func appendRaw(msg []byte, r image.Rectangle, sq image.Rectangle) []byte {
	msg = rectHeader(msg, r, encRaw)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			cr, cg, cb := pixel(x, y, sq)
			msg = append(msg, cr, cg, cb, 0)
		}
	}
	return msg
}

// appendCursor sends a 12×19 arrow with its hotspot at the tip.
func appendCursor(msg []byte) []byte {
	const w, h = 12, 19
	msg = rectHeader(msg, image.Rect(0, 0, w, h), encCursor)
	mask := make([]byte, 2*h)
	var pix []byte
	for y := range h {
		for x := range w {
			in := x <= y && x < w && y < 16 || y >= 16 && x >= 4 && x <= 7
			edge := in && (x == 0 || x == y || y == 15 || y == h-1 || x == 4 && y >= 16 || x == 7 && y >= 16)
			c := byte(255)
			if edge {
				c = 0
			}
			pix = append(pix, c, c, c, 0)
			if in {
				mask[y*2+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return append(append(msg, pix...), mask...)
}

func rectHeader(msg []byte, r image.Rectangle, enc int32) []byte {
	msg = be.AppendUint16(msg, uint16(r.Min.X))
	msg = be.AppendUint16(msg, uint16(r.Min.Y))
	msg = be.AppendUint16(msg, uint16(r.Dx()))
	msg = be.AppendUint16(msg, uint16(r.Dy()))
	return be.AppendUint32(msg, uint32(enc))
}
