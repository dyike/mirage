package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
)

func TestAdaptiveResolutionKeepsMagnificationControls(t *testing.T) {
	for _, size := range []image.Point{{390, 700}, {834, 834}} {
		t.Run(size.String(), func(t *testing.T) {
			s, h := toolbarHarness(t, 2)
			h.size = size.Mul(2)
			h.frame()
			s.panel = "zoom"
			controls := []string{"Fit", "Fill", "Actual Size"}
			for _, adaptive := range []bool{false, true, false} {
				s.screen.onCanvas = nil
				if adaptive {
					s.screen.onCanvas = func(image.Point) {}
				}
				h.frame()
				h.control(t, "Zoom panel", semantic.Unknown)
				for _, name := range controls {
					if hasSessionControl(h, name) == adaptive {
						t.Fatalf("%s visibility is wrong with adaptive resolution %v", name, adaptive)
					}
				}
				tapToolbarControl(t, h, "Zoom in")
				if s.screen.zoom != 1.25 {
					t.Fatalf("zoom in: %v", s.screen.zoom)
				}
				tapToolbarControl(t, h, "Reset zoom")
				tapToolbarControl(t, h, "Zoom out")
				if s.screen.zoom != 0.75 {
					t.Fatalf("zoom out: %v", s.screen.zoom)
				}
				tapToolbarControl(t, h, "Reset zoom")
				if s.screen.zoom != 1 {
					t.Fatalf("reset zoom: %v", s.screen.zoom)
				}
			}
		})
	}
}

func TestAdaptiveResolutionKeepsPinchAndRotation(t *testing.T) {
	s := touchScreen()
	s.mode = modeTouch
	s.upscale = true
	s.viewMode, s.zoom, s.pan = displayFill, 2, f32.Pt(50, 60)
	var requests []image.Point
	s.onCanvas = func(size image.Point) { requests = append(requests, size) }
	s.transform(image.Pt(1024, 768))
	if s.viewMode != displayFit || s.zoom != 2 || s.pan != f32.Pt(50, 60) {
		t.Fatalf("adaptation changed magnification or kept Fill: mode=%v zoom=%v pan=%v", s.viewMode, s.zoom, s.pan)
	}
	s.setDisplayMode(displayPixels)
	if s.viewMode != displayFit {
		t.Fatal("adaptive resolution accepted Actual Size")
	}
	sendTouch(s, pointer.Press, 1, 200, 200, time.Second)
	sendTouch(s, pointer.Press, 2, 400, 200, time.Second+10*time.Millisecond)
	sendTouch(s, pointer.Drag, 2, 600, 200, time.Second+20*time.Millisecond)
	if s.scale != 2 || s.zoom != 2 {
		t.Fatalf("pinch did not magnify the adaptive desktop: scale=%v zoom=%v", s.scale, s.zoom)
	}
	s.transform(image.Pt(768, 1024))
	if s.viewMode != displayFit || s.zoom != 2 {
		t.Fatalf("rotation lost adaptive magnification: mode=%v zoom=%v", s.viewMode, s.zoom)
	}
	if len(requests) != 2 || requests[1] != image.Pt(768, 1024) {
		t.Fatalf("rotation failed to adapt the remote desktop: %v", requests)
	}
	for _, event := range s.input.(*recordedInput).q {
		if event.buttons != 0 {
			t.Fatal("pinch sent a remote mouse press")
		}
	}
}
