package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func TestRememberStandardDisplayWithoutReconnecting(t *testing.T) {
	a := testApp(t)
	p, err := a.store.Put(connection.Profile{Host: "omarchy.test", Proto: connection.ProtocolVNC, Name: "Omarchy"})
	if err != nil {
		t.Fatal(err)
	}
	s := &sessionView{a: a, conn: p, displayID: 0, displaySelected: true}
	s.saveDesktopSelection()
	saved, _ := a.store.Get(p.ID)
	if saved.VNCDisplayID == nil || *saved.VNCDisplayID != 0 || s.next != nil {
		t.Fatal("zero screen ID was not saved without reconnect")
	}
	s.displaySelected = false
	s.saveDesktopSelection()
	saved, _ = a.store.Get(p.ID)
	if saved.VNCDisplayID != nil || saved.Name != "Omarchy" {
		t.Fatal("all displays or other profile fields were not preserved")
	}
}

func TestStandardDisplayMenuSwitchesEveryScreen(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.screen.uiW, s.screen.uiH = 5760, 1080
	s.desktop = &rfb.DesktopLayout{Size: image.Pt(5760, 1080)}
	for i := 0; i < 3; i++ {
		s.desktop.Screens = append(s.desktop.Screens, rfb.DesktopScreen{ID: uint32(i + 10), Bounds: image.Rect(i*1920, 0, (i+1)*1920, 1080)})
	}
	s.hideBar = false
	s.panel = "display"
	h.frame()
	h.click(t, "Display 3", semantic.Button)
	if !s.displaySelected || s.displayID != 12 || s.screen.displayCrop != image.Rect(3840, 0, 5760, 1080) {
		t.Fatal("third display was not selected")
	}
	h.click(t, "Display 1", semantic.Button)
	if s.displayID != 10 {
		t.Fatal("first display was not selected")
	}
	h.click(t, "All Displays", semantic.Button)
	if s.displaySelected || !s.screen.displayCrop.Empty() {
		t.Fatal("all displays did not clear crop")
	}
}

func TestStandardDisplaySelectionCoordinates(t *testing.T) {
	s := touchScreen()
	s.uiW, s.uiH = 4320, 1350
	s.transform(image.Pt(960, 700))
	v := &sessionView{screen: s, desktop: &rfb.DesktopLayout{Size: image.Pt(4320, 1350), Screens: []rfb.DesktopScreen{
		{ID: 7, Bounds: image.Rect(0, 0, 2400, 1350)},
		{ID: 42, Bounds: image.Rect(2400, 270, 4320, 1350)},
	}}}
	v.displayID, v.displaySelected = 42, true
	v.applyDesktopSelection()
	if s.scale != 0.5 {
		t.Fatalf("secondary scale = %v", s.scale)
	}
	center := s.remotePoint(f32.Pt(480, 350))
	if center != image.Pt(3360, 810) {
		t.Fatalf("secondary center = %v", center)
	}
	if got := s.remotePoint(f32.Pt(-100, -100)); got != image.Pt(2400, 270) {
		t.Fatalf("letterbox input escaped secondary: %v", got)
	}
	s.wheel(core.C{}, f32.Pt(0, scrollStep), center)
	for _, e := range s.input.(*recordedInput).q {
		if e.pos != center {
			t.Fatalf("wheel lost display offset: %+v", e)
		}
	}
	v.desktop.Screens[1].Bounds = image.Rect(0, 0, 1920, 1080)
	v.applyDesktopSelection()
	if s.displayCrop != image.Rect(0, 0, 1920, 1080) {
		t.Fatal("screen ID did not follow layout change")
	}
	v.desktop.Screens = v.desktop.Screens[:1]
	v.applyDesktopSelection()
	if v.displaySelected || !s.displayCrop.Empty() {
		t.Fatal("removed display did not fall back to all")
	}
}

func TestDisplaySelectionReturnsToAllAndResetsGesture(t *testing.T) {
	s := touchScreen()
	s.uiW, s.uiH = 3000, 1000
	s.transform(image.Pt(1000, 600))
	v := &sessionView{screen: s, desktop: &rfb.DesktopLayout{Screens: []rfb.DesktopScreen{{ID: 0, Bounds: image.Rect(2000, 0, 3000, 1000)}}}, displayID: 0, displaySelected: true}
	v.applyDesktopSelection()
	s.zoom, s.pan = 2, f32.Pt(50, 60)
	v.displaySelected = false
	v.applyDesktopSelection()
	if !s.displayCrop.Empty() || s.zoom != 1 || s.pan != (f32.Point{}) {
		t.Fatal("all displays retained crop or zoom")
	}
	if got := s.remotePoint(f32.Pt(500, 300)); got != image.Pt(1500, 500) {
		t.Fatalf("all displays center=%v", got)
	}
}
