package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

func TestWindowsScaleEditorSelectionPersists(t *testing.T) {
	a := testApp(t)
	a.openEditor(connection.Profile{Proto: connection.ProtocolRDP, Host: "windows.test", User: "tester"})
	h := &appHarness{root: el.Root(a)}
	h.frame()
	for range 10 {
		body := h.control(t, "Connection form", semantic.Unknown)
		if hasSessionControl(h, "Windows scale: 150%") && h.control(t, "Windows scale: 150%", semantic.Button).In(body) {
			break
		}
		at := f32.Pt(float32(body.Max.X-8), float32(body.Min.Y+body.Dy()/2))
		h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, 150)})
		h.frame()
	}
	h.click(t, "Windows scale: 150%", semantic.Button)
	assertControlSelected(t, h, "Windows scale: 150%", true)
	h.click(t, "Save", semantic.Button)
	saved := store.OpenAt(a.store.Directory()).List()
	if len(saved) != 1 || saved[0].RDPScalePercent() != 150 {
		t.Fatalf("Windows scale was not persisted: %+v", saved)
	}
}

func TestWindowsScalePanelFitsPhoneAndIsRDPOnly(t *testing.T) {
	for _, density := range []int{1, 2, 3} {
		s, h := toolbarHarness(t, density)
		h.size = image.Pt(390, 700).Mul(density)
		h.frame()
		s.conn.Proto, s.conn.RDPScale, s.panel = connection.ProtocolRDP, 200, "display"
		h.frame()
		panel := h.control(t, "Display settings panel", semantic.Unknown)
		for _, label := range []string{"Auto", "100%", "150%", "200%", "300%", "500%"} {
			bounds := revealControl(t, h, "Display settings panel", "Windows scale: "+label, semantic.Button)
			if !bounds.In(panel) || bounds.Dy() != 36*density {
				t.Fatalf("scale choice clipped or too small: %s %v panel=%v", label, bounds, panel)
			}
		}
		assertControlSelected(t, h, "Windows scale: 200%", true)
		s.conn.Proto = connection.ProtocolMac
		h.frame()
		if hasSessionControl(h, "Windows scale: Auto") {
			t.Fatal("Mac connection showed Windows scaling")
		}
	}
}
