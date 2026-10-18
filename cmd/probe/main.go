// Command probe connects to a real server without a window, for testing
// protocol changes: it reports the handshake, the display layout and the
// update rate over a few seconds, optionally clicking to check pointer
// mapping.
//
// Credentials come from flags or from ~/.config/mirage/test.env
// (MIRAGE_HOST, MIRAGE_USER, MIRAGE_PASS), which is never committed.
//
//	go run ./cmd/probe -apple -t 10s -trace /tmp/probe.log
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dyike/mirage/rfb"
)

func main() {
	env := loadEnv()
	host := flag.String("host", env["MIRAGE_HOST"], "server address")
	user := flag.String("user", env["MIRAGE_USER"], "macOS account")
	pass := flag.String("pass", env["MIRAGE_PASS"], "password")
	apple := flag.Bool("apple", false, "use the Apple dialect")
	sec := flag.Int("sec", 0, "force one security type (30, 36)")
	smooth := flag.Bool("smooth", true, "prefer Apple's 15-bit encoding")
	scale := flag.Float64("scale", 0, "ask the server to scale (ScaleFactor)")
	interval := flag.Duration("interval", 0, "Apple push interval (0 default, <0 off)")
	dur := flag.Duration("t", 5*time.Second, "how long to receive updates")
	trace := flag.String("trace", "", "trace file")
	flag.Parse()
	if *host == "" {
		log.Fatal("no host: pass -host or write ~/.config/mirage/test.env")
	}

	var updates, pixels atomic.Int64
	cfg := rfb.Config{
		Username:       *user,
		Password:       *pass,
		Apple:          *apple,
		AppleScale:     *scale,
		UpdateInterval: *interval,
		OnUpdate: func(_ *rfb.Framebuffer, dirty []image.Rectangle) {
			updates.Add(1)
			for _, r := range dirty {
				pixels.Add(int64(r.Dx() * r.Dy()))
			}
		},
		OnDisplays: func(l rfb.DisplayLayout) {
			fmt.Printf("layout: desktop %v framebuffer %v current %#x\n", l.Desktop, l.Framebuffer, l.Current)
			for _, d := range l.Displays {
				fmt.Printf("  display %d scale %v logical %v backing %v main %v\n", d.ID, d.Scale, d.Logical, d.Backing, d.Main)
			}
		},
		OnResize: func(w, h int) { fmt.Printf("size %dx%d\n", w, h) },
	}
	if *smooth {
		cfg.Encodings = append([]int32{rfb.EncAppleRGB555}, rfb.DefaultEncodings...)
	}
	if *sec != 0 {
		cfg.Security = []uint8{uint8(*sec)}
	}
	if *trace != "" {
		f, err := os.Create(*trace)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		cfg.Trace = f
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	start := time.Now()
	c, err := rfb.Dial(ctx, *host, cfg)
	if err != nil {
		log.Fatalf("dial: %v", err)
	}
	fmt.Printf("connected in %v: %q version %s %dx%d\n", time.Since(start).Round(time.Millisecond), c.Name, c.Version, c.Width(), c.Height())
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	end := time.After(*dur)
	var lastU, lastP int64
	for {
		select {
		case err := <-done:
			log.Fatalf("run: %v", err)
		case <-t.C:
			u, p := updates.Load(), pixels.Load()
			fmt.Printf("%3d updates/s %8d px/s\n", u-lastU, p-lastP)
			lastU, lastP = u, p
		case <-end:
			c.Close()
			<-done
			fmt.Printf("total %d updates in %v\n", updates.Load(), *dur)
			return
		}
	}
}

func loadEnv() map[string]string {
	m := map[string]string{}
	home, _ := os.UserHomeDir()
	f, err := os.Open(filepath.Join(home, ".config", "mirage", "test.env"))
	if err != nil {
		return m
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "="); ok && !strings.HasPrefix(k, "#") {
			m[k] = v
		}
	}
	return m
}
