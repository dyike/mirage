package capture

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPipelineValidation(t *testing.T) {
	base := Options{Test: true, Codec: "hevc", Width: 1920, Height: 1080, FPS: 60, Bitrate: 12000}
	pipeline, err := Pipeline(base)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pipeline, "vah265enc") || !strings.Contains(pipeline, "alignment=au") || !strings.Contains(pipeline, "b-frames=0") {
		t.Fatal(pipeline)
	}
	for _, modify := range []func(*Options){func(o *Options) { o.Width = 8193 }, func(o *Options) { o.Height = 3 }, func(o *Options) { o.FPS = 0 }, func(o *Options) { o.Codec = "hevc ! filesink location=x" }, func(o *Options) { o.Test = false; o.FD = -1 }} {
		o := base
		modify(&o)
		if _, err := Pipeline(o); err == nil {
			t.Fatalf("accepted %+v", o)
		}
	}
}

func TestCompositeCapture(t *testing.T) {
	if os.Getenv("MIRAGE_TEST_RFB_GPU") != "1" {
		t.Skip("opt-in multi-screen GPU capture")
	}
	for _, codec := range []string{"raw", "h264", "hevc"} {
		t.Run(codec, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			done := errors.New("captured")
			count := 0
			o := Options{Test: true, Codec: codec, Width: 640, Height: 240, FPS: 30, Bitrate: 2000, Layers: []Layer{{Width: 320, Height: 240}, {X: 320, Width: 320, Height: 240}}}
			err := Run(ctx, o, func(f Frame) error {
				if len(f.Data) == 0 {
					t.Error("empty composite")
				}
				if codec == "raw" && len(f.Data) != 640*240*4 {
					t.Errorf("invalid raw frame %d", len(f.Data))
				}
				count++
				if count == 3 {
					return done
				}
				return nil
			})
			if !errors.Is(err, done) {
				t.Fatal(err)
			}
		})
	}
}
