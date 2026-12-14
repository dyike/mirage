// Command replay decodes a server stream recorded with MIRAGE_RECORD, as fast
// as possible, and reports where the time goes. It measures the client's
// decoding alone: no network, no server, no drawing.
//
//	MIRAGE_RECORD=/tmp/session.rfb open -n dist/Mirage.app --args ...
//	go run ./cmd/replay /tmp/session.rfb
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"image"
	"io"
	"log"
	"net"
	"os"
	"sort"
	"time"

	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func main() {
	runs := flag.Int("n", 3, "replays; the fastest is reported")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: replay [-n runs] session.rfb")
	}
	data, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		log.Fatal(err)
	}
	var best *result
	for range *runs {
		r, err := replay(data)
		if err != nil {
			log.Fatal(err)
		}
		if best == nil || r.total < best.total {
			best = r
		}
	}
	best.report(len(data))
}

type result struct {
	total   time.Duration
	updates []update
}

type update struct {
	area int
	took time.Duration
}

func replay(data []byte) (*result, error) {
	client := &replayConn{r: bytes.NewReader(data)}
	res := &result{}
	last := time.Now()
	cfg := rfb.Config{
		// The recording holds the server's side of ARD (or other) auth;
		// any credentials make the client pick the same security type.
		Username: "replay", Password: "replay",
		OnUpdate: func(fb *frame.Framebuffer, dirty []image.Rectangle) {
			now := time.Now()
			area := 0
			for _, r := range dirty {
				area += r.Dx() * r.Dy()
			}
			res.updates = append(res.updates, update{area, now.Sub(last)})
			last = now
		},
	}
	start := time.Now()
	c, err := rfb.NewClient(context.Background(), client, cfg)
	if err != nil {
		return nil, fmt.Errorf("handshake: %w", err)
	}
	last = time.Now()
	err = c.Run()
	res.total = time.Since(start)
	// The recording simply stops, often mid-message.
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	return res, nil
}

func (r *result) report(size int) {
	n := len(r.updates)
	if n == 0 {
		fmt.Println("no updates in recording")
		return
	}
	var area int
	tooks := make([]time.Duration, 0, n)
	for _, u := range r.updates {
		area += u.area
		tooks = append(tooks, u.took)
	}
	sort.Slice(tooks, func(i, j int) bool { return tooks[i] < tooks[j] })
	pct := func(p float64) time.Duration { return tooks[min(n-1, int(p*float64(n)))] }
	fmt.Printf("recording: %.1f MB, %d updates, %.1f Mpx updated\n", float64(size)/1e6, n, float64(area)/1e6)
	fmt.Printf("decode total %v → %.0f updates/s, %.0f Mpx/s, %.0f MB/s of stream\n",
		r.total.Round(time.Millisecond), float64(n)/r.total.Seconds(),
		float64(area)/1e6/r.total.Seconds(), float64(size)/1e6/r.total.Seconds())
	fmt.Printf("per update: median %v  p90 %v  max %v\n",
		pct(.5).Round(time.Microsecond), pct(.9).Round(time.Microsecond), tooks[n-1].Round(time.Microsecond))
}

// replayConn plays the recording as the server's side of a connection and
// swallows whatever the client sends.
type replayConn struct{ r *bytes.Reader }

func (c *replayConn) Read(p []byte) (int, error)       { return c.r.Read(p) }
func (c *replayConn) Write(p []byte) (int, error)      { return len(p), nil }
func (c *replayConn) Close() error                     { return nil }
func (c *replayConn) LocalAddr() net.Addr              { return nil }
func (c *replayConn) RemoteAddr() net.Addr             { return nil }
func (c *replayConn) SetDeadline(time.Time) error      { return nil }
func (c *replayConn) SetReadDeadline(time.Time) error  { return nil }
func (c *replayConn) SetWriteDeadline(time.Time) error { return nil }
