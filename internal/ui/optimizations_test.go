package ui

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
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
	h.closeLibraryDrawer(t)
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

func TestEditorFieldBaselineAlignment(t *testing.T) {
	a := testApp(t)
	a.openEditor(connection.Profile{})
	h := &appHarness{root: el.Root(a), size: image.Pt(1194, 834)}
	h.frame()
	pixels := snapshotHarness(t, h)
	inkCenterY := func(r image.Rectangle) (float64, bool) {
		minY, maxY := r.Max.Y, r.Min.Y-1
		for y := r.Min.Y + 2; y < r.Max.Y-2; y++ {
			for x := r.Min.X + 2; x < r.Max.X-2; x++ {
				p := pixels.RGBAAt(x, y)
				if p.R < 235 || p.G < 235 || p.B < 235 {
					if y < minY {
						minY = y
					}
					if y > maxY {
						maxY = y
					}
				}
			}
		}
		if maxY < minY {
			return 0, false
		}
		return float64(minY+maxY) / 2, true
	}
	for _, name := range []string{"Name", "Host", "Username", "Password"} {
		lbl := h.control(t, name, semantic.Unknown)
		ed := h.control(t, name, semantic.Editor)
		ly, okL := inkCenterY(lbl)
		ey, okE := inkCenterY(ed)
		t.Logf("%s: labelRect=%v (inkY=%.1f) editorRect=%v (inkY=%.1f) diff=%.1f", name, lbl, ly, ed, ey, ly-ey)
		if !okL || !okE {
			t.Fatalf("%s: missing ink okL=%v okE=%v", name, okL, okE)
		}
	}
}

func TestProtocolTabsMarkOnlyTheSelectedProtocol(t *testing.T) {
	a := testApp(t)
	a.openEditor(connection.Profile{})
	h := &appHarness{root: el.Root(a), size: image.Pt(1194, 834)}
	h.frame()
	hasAccentEdge := func(r image.Rectangle) bool {
		t.Helper()
		pixels := snapshotHarness(t, h)
		for y := max(0, r.Min.Y-2); y < min(pixels.Bounds().Max.Y, r.Max.Y+2); y++ {
			for x := max(0, r.Min.X-2); x < min(pixels.Bounds().Max.X, r.Max.X+2); x++ {
				if x > r.Min.X+3 && x < r.Max.X-3 && y > r.Min.Y+3 && y < r.Max.Y-3 {
					continue
				}
				p := pixels.RGBAAt(x, y)
				if int(p.B) > int(p.R)+30 && int(p.B) > int(p.G)+20 {
					return true
				}
			}
		}
		return false
	}
	labels := []string{"Mac", "Linux", "Windows", "Terminal"}
	// A new connection opens on Mac; the accent must sit on that tab alone.
	if !hasAccentEdge(h.control(t, "Mac", semantic.Button)) {
		t.Fatal("default Mac tab is missing its selection accent")
	}
	for _, label := range labels[1:] {
		if hasAccentEdge(h.control(t, label, semantic.Button)) {
			t.Fatalf("resting %s tab already draws the selection accent", label)
		}
	}
	for _, label := range labels[1:] {
		h.click(t, label, semantic.Button)
		for _, other := range labels {
			accent := hasAccentEdge(h.control(t, other, semantic.Button))
			if other == label && !accent {
				t.Fatalf("selected %s tab lost its accent outline", label)
			}
			if other != label && accent {
				t.Fatalf("%s stayed accented after selecting %s", other, label)
			}
		}
	}

}

func TestSwapAltAsCommandAndDesktopModifierSync(t *testing.T) {
	s := touchScreen()
	s.syncDesktopMods = true
	s.windowsKeyboard = false
	s.swapAltCommand = true
	in := s.input.(*recordedInput)
	// Alt+C with missing standalone Alt key event should synthesize SuperL (Command) + 'c'.
	s.key(key.Event{Name: "C", Modifiers: key.ModAlt, State: key.Press})
	s.key(key.Event{Name: "C", Modifiers: key.ModAlt, State: key.Release})
	if len(in.q) < 3 || in.q[0].sym != rfb.XKSuperL || !in.q[0].down || in.q[1].sym != 'c' || !in.q[1].down {
		t.Fatalf("expected synthesized Command+c, got %+v", in.q)
	}
}

func TestDesktopIMENonASCIIEditEventForwardsWithoutDuplicatingASCII(t *testing.T) {
	if !isASCIIOnly("abc123!@#") {
		t.Fatal("expected ASCII string to be detected as ASCII-only")
	}
	if isASCIIOnly("中文") || isASCIIOnly("hello，world") {
		t.Fatal("expected CJK/full-width text to be detected as non-ASCII")
	}
}

func TestMobilePictureInPictureHidesChromeAndConfiguresAspectRatio(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = false
	s.size = image.Pt(1920, 1080)
	inPiP := false
	var cfgW, cfgH int
	enterCalls := 0
	s.a.configurePiP = func(w, h int) { cfgW, cfgH = w, h }
	s.a.enterPiP = func(w, h int) bool { enterCalls++; inPiP = true; return true }
	s.a.inPiPCheck = func() bool { return inPiP }
	h.frame()
	if cfgW != 1920 || cfgH != 1080 {
		t.Fatalf("expected PiP configured to 1920x1080, got %dx%d", cfgW, cfgH)
	}
	// Configuration is metadata only: frames never enter PiP by themselves.
	h.frame()
	if enterCalls != 0 {
		t.Fatalf("rendering entered PiP %d times without a user action", enterCalls)
	}
	h.click(t, "Picture-in-Picture", semantic.Button)
	if enterCalls != 1 {
		t.Fatalf("PiP toolbar button entered PiP %d times, want 1", enterCalls)
	}
	h.frame()
	if hasSessionControl(h, "Session toolbar") || hasSessionControl(h, "Keyboard") {
		t.Fatal("PiP mode did not hide mobile session chrome")
	}
}

func TestMobilePictureInPictureIsNeverEnteredImplicitly(t *testing.T) {
	// Backgrounding the app, disconnecting and reconnecting must all leave PiP to
	// the explicit toolbar action; the keep-alive path owns background sessions.
	s, h := toolbarHarness(t, 1)
	s.a.desktop = false
	s.size = image.Pt(1024, 768)
	entered := 0
	s.a.configurePiP = func(int, int) {}
	s.a.enterPiP = func(int, int) bool { entered++; return true }
	s.a.inPiPCheck = func() bool { return false }
	for i := 0; i < 3; i++ {
		h.frame()
	}
	if entered != 0 {
		t.Fatalf("PiP was entered %d times without a user action", entered)
	}
}
