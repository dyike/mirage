//go:build darwin && arm64 && !nometal

package ui

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	gioapp "github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/gio/gpu/headless"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/mirage/pkg/media/video"
)

func TestNativeVideoSurvivesDecoderBurstBeforeRender(t *testing.T) {
	for _, tc := range []struct {
		codec video.Codec
		file  string
		aud   int
	}{
		{video.H264, "red.h264", 9},
		{video.HEVC, "red_blue.hevc", 35},
	} {
		t.Run(tc.codec.String(), func(t *testing.T) {
			stream, err := os.ReadFile(filepath.Join("..", "..", "pkg", "media", "video", "testdata", tc.file))
			if err != nil {
				// Device test bundles carry the same fixtures beside the executable.
				executable, _ := os.Executable()
				stream, err = os.ReadFile(filepath.Join(filepath.Dir(executable), "testdata", tc.file))
			}
			if err != nil {
				t.Fatal(err)
			}
			var units [][][]byte
			for _, nal := range video.SplitAnnexB(stream) {
				if video.NALType(tc.codec, nal) == tc.aud || len(units) == 0 {
					units = append(units, nil)
					if video.NALType(tc.codec, nal) == tc.aud {
						continue
					}
				}
				units[len(units)-1] = append(units[len(units)-1], nal)
			}
			s := touchScreen()
			d, err := video.NewDecoder(tc.codec, s.videoFrame)
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			d.SetCPUFrames(false)
			const w, h = 320, 242 // exercise decoder row padding as well
			window, err := headless.NewWindow(w, h)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				window.Release()
				s.mu.Lock()
				for _, buffer := range s.vids {
					video.ReleaseBuffer(buffer)
				}
				video.ReleaseBuffer(s.pendingVideo.Buffer)
				s.vids, s.pendingVideo, s.lastVideo = [3]uintptr{}, video.Frame{}, false
				s.mu.Unlock()
			}()
			if err := d.Decode(units[0]); err != nil {
				t.Fatal(err)
			}
			s.showVideo()
			s.scale = 1
			var ops op.Ops
			var router input.Router
			build := func() {
				ops.Reset()
				gtx := gioapp.NewContext(&ops, gioapp.FrameEvent{Now: time.Now(), Size: image.Pt(w, h), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Source: router.Source()})
				if !s.draw(gtx) {
					t.Fatal("video did not build drawing ops")
				}
			}
			build() // renderer has not consumed these ops yet
			first := s.vids[0]
			for range 12 {
				for _, unit := range units {
					if err := d.Decode(unit); err != nil {
						t.Fatal(err)
					}
				}
			}
			if s.vids[0] != first {
				t.Fatal("decoder retired the unrendered picture")
			}
			checkColor := func(img *image.RGBA, blue bool) {
				t.Helper()
				if img == nil || img.Rect.Size() != image.Pt(w, h) {
					t.Fatal("invalid native image")
				}
				for y := range h {
					for x := range w {
						c := img.RGBAAt(x, y)
						red, other := c.R, c.B
						if blue {
							red, other = c.B, c.R
						}
						if red < 220 || other > 20 || c.G > 20 || c.A != 255 {
							t.Fatalf("corrupted pixel at (%d,%d): %v (blue=%v)", x, y, c, blue)
						}
					}
				}
			}
			checkColor(video.Snapshot(first), false)
			if err := window.Frame(&ops); err != nil {
				t.Fatal(err)
			}
			shot := image.NewRGBA(image.Rect(0, 0, w, h))
			if err := window.Screenshot(shot); err != nil {
				t.Fatal(err)
			}
			checkColor(shot, false) // the original red picture, across every column
			checkColor(s.snapshot().(*image.RGBA), tc.codec == video.HEVC)
			s.showVideo()
			build()
			if err := window.Frame(&ops); err != nil {
				t.Fatal(err)
			}
			if err := window.Screenshot(shot); err != nil {
				t.Fatal(err)
			}
			checkColor(shot, tc.codec == video.HEVC)
		})
	}
}
