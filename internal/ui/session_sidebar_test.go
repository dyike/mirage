package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
)

func TestDesktopConnectionSidebarKeepsSessionAndCanvas(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	other, err := s.a.store.Put(connection.Profile{Name: "Work PC", Host: "pc.example:3389", Proto: connection.ProtocolRDP, Group: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	h.frame()
	canvas := s.screen.viewSize
	scale := s.screen.scale
	tapToolbarControl(t, h, "Hide connections")
	if !s.a.store.Preferences().SidebarCollapsed || hasSessionControl(h, "Session connections sidebar") {
		t.Fatal("sidebar collapse was not persisted")
	}
	tapToolbarControl(t, h, "Show connections")
	if s.screen.viewSize != canvas || s.screen.scale != scale || s.a.sess != s {
		t.Fatal("sidebar toggling changed or replaced the remote canvas")
	}
	tapToolbarControl(t, h, "Session connection: Work PC")
	if s.a.sess != s || s.a.lib.sessionTarget == nil || s.a.prompt != nil {
		t.Fatal("selecting another connection ended the current session")
	}
	tapToolbarControl(t, h, "Keep current connection")
	if s.a.lib.sessionTarget != nil || s.a.sess != s {
		t.Fatal("canceling a switch changed the current session")
	}
	s.a.lib.query = "no-match"
	h.frame()
	if hasSessionControl(h, "Session connection: Work PC") || !hasSessionControl(h, "Session connection: Studio Mac") {
		t.Fatal("search did not filter saved connections or hid the current session")
	}
	s.a.lib.query = "Work"
	h.frame()
	tapToolbarControl(t, h, "New Connection")
	if s.a.editor == nil || !hasSessionControl(h, "Save connection") || hasSessionControl(h, "Save & Connect") {
		t.Fatal("adding a connection during a session did not use save-only mode")
	}
	s.a.closeEditor()
	h.frame()
	tapToolbarControl(t, h, "Session connection: Work PC")
	tapToolbarControl(t, h, "Switch connection")
	if s.a.sess != nil || s.a.prompt == nil || s.a.prompt.c.ID != other.ID {
		t.Fatal("confirmed switch did not start authentication for the selected connection")
	}
}

func TestDesktopConnectionSidebarFitsAndDoesNotCoverToolbar(t *testing.T) {
	for _, density := range []int{1, 2} {
		for _, size := range []image.Point{{1194, 834}, {480, 360}} {
			s, h := toolbarHarness(t, density)
			s.a.desktop = true
			h.size = size.Mul(density)
			for _, keys := range []bool{false, true} {
				s.desktopKeys = keys
				h.frame()
				bar := h.control(t, "Desktop toolbar", semantic.Unknown)
				side := h.control(t, "Session connections sidebar", semantic.Unknown)
				if !side.In(image.Rectangle{Max: h.size}) || side.Overlaps(bar) {
					t.Fatalf("sidebar exceeds viewport or covers toolbar: %v", side)
				}
				if keys && side.Overlaps(h.control(t, "Desktop special keys", semantic.Unknown)) {
					t.Fatal("sidebar covers special keys")
				}
			}
		}
	}
}
