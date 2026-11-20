package ui

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

func TestDarkModeAppearanceToggleAndPersistence(t *testing.T) {
	t.Cleanup(func() { applyTheme(false) })
	a := testApp(t)
	a.desktop = true
	h := &appHarness{root: a.WindowContent(), size: image.Pt(1280, 840)}
	h.frame()
	if activeDarkTheme || colGround != lightPalette.ground {
		t.Fatalf("expected initial light theme, got dark=%v ground=%v", activeDarkTheme, colGround)
	}
	a.openSettings()
	h.frame()
	lightBounds := h.control(t, "Light appearance", semantic.Button)
	darkBounds := h.control(t, "Dark appearance", semantic.Button)
	t.Logf("lightBounds=%v darkBounds=%v", lightBounds, darkBounds)
	h.click(t, "Dark appearance", semantic.Button)
	h.frame()
	if !activeDarkTheme || colGround != darkPalette.ground {
		t.Fatalf("expected dark theme immediately on click, got dark=%v ground=%v", activeDarkTheme, colGround)
	}
	reopened := store.OpenAt(a.store.Directory())
	if reopened.Preferences().Appearance != "dark" {
		t.Fatalf("appearance preference did not persist immediately: %q", reopened.Preferences().Appearance)
	}
	// Verify rendered pixels actually switched to dark background.
	pixels := snapshotHarness(t, h)
	if got := color.NRGBAModel.Convert(pixels.At(640, 20)); got != darkPalette.ground {
		t.Fatalf("titlebar did not render dark background: got %v want %v", got, darkPalette.ground)
	}
	// Switching back to light restores light palette immediately.
	h.click(t, "Light appearance", semantic.Button)
	h.frame()
	if activeDarkTheme || colGround != lightPalette.ground {
		t.Fatalf("expected light theme after restoring, got dark=%v ground=%v", activeDarkTheme, colGround)
	}
}

func TestLibrarySearchByGroupAndClearButton(t *testing.T) {
	a := testApp(t)
	_, err := a.store.Put(connection.Profile{Name: "Alpha", Host: "alpha.local", Proto: connection.ProtocolMac, Group: "Studio", Favorite: true, LastUsed: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.store.Put(connection.Profile{Name: "Beta", Host: "beta.local", Proto: connection.ProtocolSSH, Group: "Cloud"})
	if err != nil {
		t.Fatal(err)
	}
	a.lib.query = "studio"
	visible := a.lib.visible(a.store.List())
	if len(visible) != 1 || visible[0].Name != "Alpha" {
		t.Fatalf("expected group search to match Alpha, got %+v", visible)
	}
	a.lib.query = "ssh"
	visible = a.lib.visible(a.store.List())
	if len(visible) != 1 || visible[0].Name != "Beta" {
		t.Fatalf("expected protocol search to match Beta, got %+v", visible)
	}
	h := &appHarness{root: el.Root(a), size: image.Pt(1100, 800)}
	h.frame()
	h.click(t, "Clear search", semantic.Button)
	if a.lib.query != "" {
		t.Fatalf("clear search button did not reset query: %q", a.lib.query)
	}
}

func TestLibraryActiveSessionSelectsExistingInsteadOfRedialing(t *testing.T) {
	a := testApp(t)
	p, err := a.store.Put(connection.Profile{Name: "Workstation", Host: "ws.local", Proto: connection.ProtocolVNC})
	if err != nil {
		t.Fatal(err)
	}
	existing := &sessionView{a: a, conn: p, screen: newScreen()}
	a.sessions = []*sessionView{existing}
	h := &appHarness{root: el.Root(a), size: image.Pt(1100, 800)}
	h.frame()
	h.click(t, "Connect to Workstation", semantic.Button)
	if a.sess != existing {
		t.Fatal("clicking active connection card did not switch to existing session")
	}
}

func TestThumbnailAsyncLoadsFromDisk(t *testing.T) {
	dir := t.TempDir()
	s1 := store.OpenAt(dir)
	p, err := s1.Put(connection.Profile{Name: "Host", Host: "host.local"})
	if err != nil {
		t.Fatal(err)
	}
	src := image.NewRGBA(image.Rect(0, 0, 64, 64))
	src.SetRGBA(0, 0, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	s1.SaveThumbnail(p.ID, src)

	s2 := store.OpenAt(dir)
	ready := make(chan struct{}, 1)
	if img := s2.ThumbnailAsync(p.ID, func() { ready <- struct{}{} }); img != nil {
		t.Fatal("expected first async thumbnail call on fresh store to return nil before background decode")
	}
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for async thumbnail decode")
	}
	if img := s2.ThumbnailAsync(p.ID, nil); img == nil {
		t.Fatal("expected cached thumbnail after async decode completed")
	}
}
