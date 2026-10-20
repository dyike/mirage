package ui

import (
	"fmt"
	"image"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
)

func TestVideoPresetDefaultsAndConnectionEditor(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	h := &appHarness{root: el.Root(a)}
	h.frame()
	h.click(t, "Video profile: Balanced", semantic.Button)
	h.click(t, "Save", semantic.Button)
	if a.store.Preferences().VideoPreset != connection.VideoBalanced {
		t.Fatal("video default was not saved")
	}
	a.openEditor(connection.Profile{})
	a.editor.c.Host, a.editor.c.User = "studio.local", "tester"
	if a.editor.c.VideoPreset != connection.VideoBalanced {
		t.Fatal("new connection did not inherit the video default")
	}
	h.frame()
	body := h.control(t, "Connection form", semantic.Unknown)
	at := f32.Pt(float32(body.Min.X+body.Dx()/2), float32(body.Min.Y+body.Dy()/2))
	h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, 350)})
	h.frame()
	h.click(t, "Video profile: High Quality", semantic.Button)
	h.click(t, "Save", semantic.Button)
	profiles := a.store.List()
	if len(profiles) != 1 || profiles[0].VideoPreset != connection.VideoHigh || profiles[0].Quality != connection.QualityAuto {
		t.Fatalf("editor did not save video selection independently of quality: %+v", profiles)
	}
}

func TestVideoPresetSessionPanelFitsAndOnlyShowsForMacAuto(t *testing.T) {
	for _, density := range []int{1, 2} {
		t.Run(fmt.Sprint(density), func(t *testing.T) {
			s, h := toolbarHarness(t, density)
			s.conn.Proto, s.conn.Quality, s.panel = connection.ProtocolMac, connection.QualityAuto, "display"
			h.frame()
			for _, preset := range videoPresetOptions {
				bounds := h.control(t, "Video profile: "+preset.label, semantic.Button)
				if bounds.Dy() < 44*density || !bounds.In(image.Rectangle{Max: h.size}) {
					t.Fatalf("video choice clipped or too small: %s %v", preset.label, bounds)
				}
			}
			s.conn.Quality = connection.QualityClear
			h.frame()
			if hasSessionControl(h, "Video profile: Auto") {
				t.Fatal("lossless session showed video-only settings")
			}
			s.conn.Proto, s.conn.Quality = connection.ProtocolVNC, connection.QualityAuto
			h.frame()
			if hasSessionControl(h, "Video profile: Auto") {
				t.Fatal("VNC session showed Mac video settings")
			}
		})
	}
}
