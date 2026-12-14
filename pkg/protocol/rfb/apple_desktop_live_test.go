package rfb

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dyike/mirage/pkg/media/frame"
)

func TestAppleAdaptiveDesktopLiveServer(t *testing.T) {
	if os.Getenv("MIRAGE_LIVE_DISPLAY_TEST") != "1" {
		t.Skip("explicit live display probe")
	}
	home, _ := os.UserHomeDir()
	data, err := os.ReadFile(filepath.Join(home, ".config/mirage/test.env"))
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && !strings.HasPrefix(k, "#") {
			env[k] = v
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	pictures := make(chan image.Point, 32)
	c, err := Dial(ctx, env["MIRAGE_HOST"], Config{
		Username: env["MIRAGE_USER"], Password: env["MIRAGE_PASS"], Apple: true,
		MediaStream: true, NoAudio: true, MuteAudio: true,
		Trace:             displayProbeTrace{t},
		DynamicResolution: true, DesktopSize: image.Pt(1600, 1000), DesktopScale: 200,
		OnUpdate: func(fb *frame.Framebuffer, dirty []image.Rectangle) {
			if len(dirty) == 0 || len(fb.Pix) == 0 {
				return
			}
			select {
			case pictures <- image.Pt(fb.W, fb.H):
			default:
			}
		},
	})
	if err != nil {
		t.Fatal("live display connection failed")
	}
	defer c.Close()
	if !c.UsesAppleVirtualDisplay() {
		t.Skip("test Mac does not advertise native virtual display configuration")
	}
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	wait := func(want image.Point) {
		t.Helper()
		var last image.Point
		for {
			select {
			case size := <-pictures:
				last = size
				if size == want {
					t.Logf("received desktop pixels at %dx%d", size.X, size.Y)
					return
				}
			case <-done:
				t.Fatal("session ended before requested display appeared")
			case <-ctx.Done():
				t.Fatalf("desktop never reached %v; last picture %v", want, last)
			}
		}
	}
	wait(image.Pt(1600, 1000))
	if err := c.Resize(1000, 1600, 200); err != nil {
		t.Fatal(err)
	}
	wait(image.Pt(1000, 1600))
	if err := c.Resize(1600, 1000, 100); err != nil {
		t.Fatal(err)
	}
	wait(image.Pt(1600, 1000))
	c.Close()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("display session did not stop")
	}
}

type displayProbeTrace struct{ t *testing.T }

func (w displayProbeTrace) Write(b []byte) (int, error) {
	for _, label := range []string{"adaptive Apple desktop", "display layout", "media answer:", "media ports ", "media stream ", "media restart:", "media offer "} {
		if strings.Contains(string(b), label) {
			w.t.Log(strings.TrimSpace(string(b)))
			break
		}
	}
	return len(b), nil
}
