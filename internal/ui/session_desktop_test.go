package ui

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/session"
)

func TestDesktopChromeReservesCanvas(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{1194, 834}, {800, 600}, {480, 360}} {
			t.Run(fmt.Sprintf("%v/%d", size, density), func(t *testing.T) {
				s, h := toolbarHarness(t, density)
				s.a.desktop = true
				h.size = size.Mul(density)
				h.frame()
				check := func() {
					t.Helper()
					canvas := h.control(t, "Remote desktop canvas", semantic.Unknown)
					bar := h.control(t, "Desktop toolbar", semantic.Unknown)
					if canvas.Overlaps(bar) || !canvas.In(image.Rectangle{Max: h.size}) || s.screen.viewSize != canvas.Size() {
						t.Fatalf("canvas does not reserve chrome: canvas=%v bar=%v screen=%v", canvas, bar, s.screen.viewSize)
					}
					for _, name := range []string{"Desktop special keys"} {
						if hasSessionControl(h, name) {
							bounds := h.control(t, name, semantic.Unknown)
							if bounds.Overlaps(canvas) || !bounds.In(image.Rectangle{Max: h.size}) {
								t.Fatalf("%s covers canvas or exceeds window: %v canvas=%v", name, bounds, canvas)
							}
						}
					}
				}
				check()
				s.desktopKeys = true
				h.frame()
				check()
				canvasBefore := s.screen.viewSize
				scaleBefore := s.screen.scale
				for _, panel := range []string{"display", "input", "zoom"} {
					s.panel = panel
					h.frame()
					check()
					popup := h.control(t, "Desktop tools popup", semantic.Unknown)
					if s.screen.viewSize != canvasBefore || s.screen.scale != scaleBefore || !popup.In(image.Rectangle{Max: h.size}) {
						t.Fatalf("popup changed the remote canvas or exceeded the window: popup=%v canvas=%v", popup, s.screen.viewSize)
					}
					tapToolbarControl(t, h, "Close session tools")
				}
				tapToolbarControl(t, h, "Collapse menu")
				check()
				if hasSessionControl(h, "Desktop special keys") || hasSessionControl(h, "Desktop tools popup") {
					t.Fatal("collapsed menu retained expanded tools")
				}
				tapToolbarControl(t, h, "Expand menu")
				check()
				if len(s.screen.input.(*recordedInput).q) != 0 {
					t.Fatal("local controls sent remote input")
				}
			})
		}
	}
}

func TestDesktopSpecialKeysAndPreview(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	h.frame()
	tapToolbarControl(t, h, "Special keys")
	tapToolbarControl(t, h, "F1")
	if len(s.screen.input.(*recordedInput).q) != 2 {
		t.Fatal("F1 did not send a down/up pair")
	}
	tapToolbarControl(t, h, "Hide special keys")
	if s.desktopKeys {
		t.Fatal("special keys did not close")
	}
	if dir := os.Getenv("MIRAGE_DESKTOP_PREVIEW"); dir != "" {
		s.conn.Proto, s.conn.Host = connection.ProtocolMac, "studio.local:5900"
		for _, profile := range []connection.Profile{
			{Name: "Work PC", Host: "work-pc.local:3389", Proto: connection.ProtocolRDP, Group: "Office"},
			{Name: "Linux desktop", Host: "linux.local:5900", Proto: connection.ProtocolVNC, Group: "Lab"},
		} {
			if _, err := s.a.store.Put(profile); err != nil {
				t.Fatal(err)
			}
		}
		for _, state := range []string{"expanded", "panel", "input", "collapsed"} {
			s.desktopKeys = true
			s.panel = ""
			s.hideBar = state == "collapsed"
			if state == "panel" {
				s.panel = "zoom"
			}
			if state == "input" {
				s.panel = "input"
			}
			h.frame()
			img := snapshotHarness(t, h)
			file, err := os.Create(filepath.Join(dir, "desktop-"+state+".png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, img)
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestDesktopInputUsesAvailablePopupHeight(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop, s.desktopKeys = true, true
	s.panel = "input"
	h.frame()
	content := h.control(t, "Desktop tools content", semantic.Unknown)
	input := h.control(t, "Input mode panel", semantic.Unknown)
	last := h.control(t, "Custom…", semantic.Button)
	if !input.In(content) || !last.In(content) || content.Dy() <= sessionPanelMaxHeight {
		t.Fatalf("desktop input still uses a short nested scroll region: input=%v content=%v last=%v", input, content, last)
	}
}

func TestDesktopConnectionInfoUsesCompactRows(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.client = &session.Client{}
	s.a.desktop = true
	s.showInfo = true
	h.size = image.Pt(980, 740)
	h.frame()
	popup := h.control(t, "Desktop tools popup", semantic.Unknown)
	labels := []string{"Protocol", "Transport", "Bitrate", "Resolution", "FPS", "Latency", "Video Encoder", "Audio Encoder", "Video Decoder", "Audio Decoder", "Hardware Decode"}
	fields := s.connectionInfoFields(s.infoStats)
	for i, label := range labels {
		if fields[i].label != label {
			t.Fatalf("field %d: %q", i, fields[i].label)
		}
		row := h.control(t, fields[i].name, semantic.Unknown)
		if !row.In(popup) || row.Dy() > 30 {
			t.Fatalf("row is stacked or clipped: %s %v popup=%v", label, row, popup)
		}
	}
	if hasSessionControl(h, "Session tools") {
		t.Fatal("connection info has a duplicate tools heading")
	}
	if dir := os.Getenv("MIRAGE_DESKTOP_PREVIEW"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "desktop-info.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, snapshotHarness(t, h)); err != nil {
			t.Fatal(err)
		}
	}
}
