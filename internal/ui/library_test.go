package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

func TestWeatherLibraryIPhoneInteractions(t *testing.T) {
	for _, width := range []int{360, 393, 430} {
		for _, density := range []int{1, 2} {
			t.Run(fmt.Sprintf("%d@%dx", width, density), func(t *testing.T) {
				a := testApp(t)
				_, err := a.store.Put(connection.Profile{Name: "Studio Mac", Host: "studio.local", Proto: connection.ProtocolMac})
				if err != nil {
					t.Fatal(err)
				}
				h := &appHarness{root: el.Root(a), size: image.Pt(width, 844).Mul(density), metric: unit.Metric{PxPerDp: float32(density), PxPerSp: float32(density)}}
				h.frame()

				add := h.control(t, "Add connection", semantic.Button)
				if !add.In(image.Rectangle{Max: h.size}) {
					t.Fatalf("add button clipped: %v", add)
				}
				more := h.control(t, "Library options", semantic.Button)
				if !more.In(image.Rectangle{Max: h.size}) {
					t.Fatalf("more button clipped: %v", more)
				}
				h.control(t, "Search connections", semantic.Editor)
				h.control(t, "Connect to Studio Mac", semantic.Button)

				// Open the subtle ••• menu to reach Scan Nearby and Settings without duplicating Add.
				h.click(t, "Library options", semantic.Button)
				if h.hasControl("New Connection", semantic.Button) {
					t.Fatal("duplicate New Connection row shown in library menu")
				}
				h.control(t, "Scan Nearby", semantic.Button)
				h.click(t, "Settings", semantic.Button)
				if a.settings == nil {
					t.Fatal("settings did not open from library menu")
				}
				a.closeSettings()
				h.frame()

				// Search-to-add flow opens the editor prefilled with the typed host.
				a.lib.query = "192.168.5.82"
				h.frame()
				h.click(t, "Quick add 192.168.5.82", semantic.Button)
				if a.editor == nil || a.editor.c.Host != "192.168.5.82" {
					t.Fatalf("quick add did not open editor with host: %+v", a.editor)
				}
			})
		}
	}
}

func TestWeatherLibraryIPadOverlayDrawer(t *testing.T) {
	for _, width := range []int{744, 819} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := testApp(t)
			mac, err := a.store.Put(connection.Profile{Name: "Studio Mac", Host: "studio.local", Proto: connection.ProtocolMac})
			if err != nil {
				t.Fatal(err)
			}
			_, err = a.store.Put(connection.Profile{Name: "Build SSH", Host: "build.local", User: "dev", Proto: connection.ProtocolSSH})
			if err != nil {
				t.Fatal(err)
			}
			h := &appHarness{root: el.Root(a), size: image.Pt(width, 960)}
			h.frame()

			// Drawer starts open with edge-to-edge sidebar controls and dimmed right scrim.
			h.control(t, "Hide sidebar", semantic.Button)
			h.control(t, "Library options", semantic.Button)
			h.control(t, "Search connections", semantic.Editor)
			h.control(t, "Dismiss sidebar", semantic.Button)

			// Selecting a card updates selection and closes the overlay drawer.
			h.click(t, "Select Build SSH", semantic.Button)
			if a.lib.selectedID == mac.ID || a.lib.sidebarVisible(float32(width), float32(960)) {
				t.Fatal("selecting a card did not switch machine and dismiss drawer")
			}
			h.frameAt(time.Now().Add(sidebarMotionDuration))
			// Collapsed state exposes Show sidebar + full-width detail dashboard.
			h.control(t, "Show sidebar", semantic.Button)
			h.control(t, "Connect to Build SSH", semantic.Button)

			// Preference survives reopening the store.
			reopened := store.OpenAt(a.store.Directory())
			if !reopened.Preferences().SidebarCollapsed {
				t.Fatal("collapsed drawer state did not persist")
			}

			// Re-open drawer, then dismiss via the right-side scrim.
			h.click(t, "Show sidebar", semantic.Button)
			if !a.lib.sidebarVisible(float32(width), float32(960)) {
				t.Fatal("drawer did not reopen")
			}
			h.click(t, "Dismiss sidebar", semantic.Button)
			if a.lib.sidebarVisible(float32(width), float32(960)) {
				t.Fatal("tapping scrim did not dismiss drawer")
			}
		})
	}
}

func TestWeatherLibraryPreviewScreenshots(t *testing.T) {
	dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS")
	if dir == "" {
		t.Skip("set MIRAGE_TEST_SCREENSHOTS")
	}
	save := func(name string, h *appHarness) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, snapshotHarness(t, h)); err != nil {
			t.Fatal(err)
		}
	}
	seed := func() *App {
		a := testApp(t)
		now := time.Now()
		mac, _ := a.store.Put(connection.Profile{Name: "Studio Mac", Host: "192.168.5.82", User: "ityike", Proto: connection.ProtocolMac, Favorite: true, Quality: connection.QualityAuto, Clip: true, Remember: true, LastUsed: now.Add(-3 * time.Minute)})
		sshHost, _ := a.store.Put(connection.Profile{Name: "Mac-mini", Host: "192.168.5.82", User: "ityike", Proto: connection.ProtocolSSH, SSHKeepSession: true, SSHSession: "mirage-2c620ff1", Favorite: true, LastUsed: now.Add(-1 * time.Minute)})
		_, _ = a.store.Put(connection.Profile{Name: "Home Linux", Host: "192.168.5.112:5900", Proto: connection.ProtocolVNC, LastUsed: now.Add(-2 * time.Hour)})
		_, _ = a.store.Put(connection.Profile{Name: "Workstation", Host: "10.0.0.14", User: "admin", Proto: connection.ProtocolRDP, LastUsed: now.Add(-18 * time.Hour)})
		thumb := image.NewRGBA(image.Rect(0, 0, 640, 400))
		for y := 0; y < 400; y++ {
			for x := 0; x < 640; x++ {
				thumb.SetRGBA(x, y, color.RGBA{R: uint8(32 + y/12), G: uint8(58 + x/16), B: uint8(92 + y/10), A: 255})
			}
		}
		a.store.SaveThumbnail(mac.ID, thumb)
		activeSSH := &sessionView{a: a, conn: sshHost, screen: newScreen(), sshTitle: "agy", sshDirectory: "/Users/ityike/Code/mirage"}
		a.sshTabs = []*sessionView{activeSSH}
		a.lib.selectedID = sshHost.ID
		return a
	}

	// 1. iPad with Weather drawer open over dimmed detail canvas
	a := seed()
	hPad := &appHarness{root: el.Root(a), size: image.Pt(744, 1133)}
	hPad.frame()
	save("01-ipad-drawer-open.png", hPad)

	// 2. iPad with drawer closed (full-screen SSH Bento dashboard)
	a.lib.setSidebarCollapsed(true)
	hPad.frame()
	save("02-ipad-detail-ssh.png", hPad)

	// 3. iPad with drawer closed (full-screen Mac Screen Sharing Bento dashboard)
	for _, c := range a.store.List() {
		if c.Proto == connection.ProtocolMac {
			a.lib.selectedID = c.ID
			break
		}
	}
	hPad.frame()
	save("03-ipad-detail-mac.png", hPad)

	// 4. iPhone populated Weather cards + bottom active-session pill
	aPhone := seed()
	hPhone := &appHarness{root: el.Root(aPhone), size: image.Pt(393, 852)}
	hPhone.frame()
	save("04-iphone-home.png", hPhone)

	// 5. iPhone Settings opened in native bottom Sheet mode
	aPhone.openSettings()
	hPhone.frame()
	save("05-iphone-settings-sheet.png", hPhone)

	// 6. iPad Settings opened in native Page Sheet mode
	a.openSettings()
	hPad.frame()
	save("06-ipad-settings-sheet.png", hPad)
}

func TestWideTabletKeepsSidebarOnSelection(t *testing.T) {
	for _, width := range []int{820, 834, 1024, 1194} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := testApp(t)
			for _, name := range []string{"Build", "Studio"} {
				if _, err := a.store.Put(connection.Profile{Name: name, Host: name + ".local", Proto: connection.ProtocolSSH}); err != nil {
					t.Fatal(err)
				}
			}
			h := &appHarness{root: el.Root(a), size: image.Pt(width, 960)}
			h.frame()
			h.click(t, "Select Build", semantic.Button)
			h.control(t, "Select Studio", semantic.Button)
			if h.hasControl("Dismiss sidebar", semantic.Button) {
				t.Fatal("unexpected overlay")
			}
			h.click(t, "Options for Build", semantic.Button)
			h.control(t, "Add to Favorites", semantic.Button)
		})
	}
}

func TestLibraryAddAndSearch(t *testing.T) {
	for _, width := range []int{375, 834, 1194} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := testApp(t)
			h := &appHarness{root: el.Root(a), size: image.Pt(width, 844)}
			h.frame()
			for _, label := range []string{"Add connection", "Create connection"} {
				h.click(t, label, semantic.Button)
				if a.editor == nil {
					t.Fatalf("%s did not open the editor", label)
				}
				h.click(t, "Cancel", semantic.Button)
			}
			if _, err := a.store.Put(connection.Profile{Name: "Office", User: "alex", Host: "pc.local", Proto: connection.ProtocolRDP}); err != nil {
				t.Fatal(err)
			}
			name := "Select Office"
			if width < 700 {
				name = "Connect to Office"
			}
			for _, q := range []string{"RDP", "Alex@pc.local"} {
				a.lib.query = q
				h.frame()
				card := h.control(t, name, semantic.Button)
				add := h.control(t, "Quick add "+q, semantic.Button)
				if card.Max.Y > add.Min.Y {
					t.Fatalf("expected saved computer above quick add: %v %v", card, add)
				}
			}
		})
	}
}

func TestIPadLibraryActions(t *testing.T) {
	for _, width := range []int{744, 834, 1194} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := testApp(t)
			h := &appHarness{root: el.Root(a), size: image.Pt(width, 834)}
			h.frame()
			h.control(t, "Add connection", semantic.Button)
			h.click(t, "Library options", semantic.Button)
			if row := h.control(t, "Scan Nearby", semantic.Button); row.Min.X < 0 || row.Max.X > sidebarWidth {
				t.Fatalf("menu extends outside sidebar: %v", row)
			}
			h.control(t, "Settings", semantic.Button)
			if h.hasControl("New Connection", semantic.Button) {
				t.Fatal("menu duplicates the add button")
			}
			h.click(t, "Filter: All", semantic.Button)
			h.click(t, "Hide sidebar", semantic.Button)
			if h.hasControl("Library options", semantic.Button) {
				t.Fatal("menu should stay in sidebar")
			}
			h.newConnection(t)
			if a.editor == nil {
				t.Fatal("add button did not open editor")
			}
		})
	}
}

func TestDesktopLibraryOptions(t *testing.T) {
	for _, titleNavigation := range []bool{false, true} {
		for _, width := range []int{640, 1194} {
			t.Run(fmt.Sprintf("title=%t/width=%d", titleNavigation, width), func(t *testing.T) {
				a := testApp(t)
				a.desktop, a.titleNavigation = true, titleNavigation
				h := &appHarness{root: el.Root(a), size: image.Pt(width, 834)}
				h.frame()
				add := h.control(t, "Add connection", semantic.Button)
				if width >= 700 && a.useLibraryShell() {
					filter := h.control(t, "Filter connections", semantic.Button)
					if h.hasControl("Scan nearby computers", semantic.Button) {
						t.Fatal("unexpected second nearby entry beside the search field")
					}
					settings := h.control(t, "Settings", semantic.Button)
					if add.Max.Y > filter.Min.Y || filter.Max.X > sidebarWidth || settings.Min.Y < h.size.Y-64 {
						t.Fatalf("misplaced sidebar controls: add %v, filter %v, settings %v", add, filter, settings)
					}
					h.click(t, "Filter connections", semantic.Button)
					h.control(t, "Filter: Nearby", semantic.Button)
					h.click(t, "Filter: SSH", semantic.Button)
					if a.lib.section != "ssh" || a.lib.topMenuOpen {
						t.Fatal("SSH filter was not applied")
					}
				} else {
					more := h.control(t, "Library options", semantic.Button)
					h.click(t, "Library options", semantic.Button)
					row := h.control(t, "Scan Nearby", semantic.Button)
					if width >= 700 && (add.Max.X > more.Min.X || more.Max.X > sidebarWidth || row.Max.X > sidebarWidth) {
						t.Fatalf("sidebar actions misaligned: %v %v %v", add, more, row)
					}
					if h.hasControl("New Connection", semantic.Button) {
						t.Fatal("menu duplicates the add button")
					}
				}
				h.click(t, "Settings", semantic.Button)
				if a.settings == nil {
					t.Fatal("settings did not open")
				}
			})
		}
	}
}

func TestMacAddStaysLeftWhenSidebarCollapses(t *testing.T) {
	a := testApp(t)
	a.desktop, a.titleNavigation = true, true
	if !a.useLibraryShell() {
		t.Skip("macOS AppShell only")
	}
	h := &appHarness{root: el.Root(a), size: image.Pt(1194, 834)}
	h.frame()
	a.lib.shell.SetCollapsed(true)
	for _, width := range []int{1194, 640} {
		h.size.X = width
		h.frame()
		add := h.control(t, "Add connection", semantic.Button)
		if add.Max.X > sidebarWidth || !add.In(image.Rectangle{Max: h.size}) {
			t.Fatalf("add button outside left toolbar at %d: %v", width, add)
		}
	}
	h.click(t, "Add connection", semantic.Button)
	if a.editor == nil {
		t.Fatal("collapsed toolbar did not open editor")
	}
}

func TestExternalTitlebarLibrary(t *testing.T) {
	a := testApp(t)
	a.desktop, a.externalTitlebar = true, true
	if _, err := a.store.Put(connection.Profile{Name: "Office", Host: "office.local", Proto: connection.ProtocolSSH}); err != nil {
		t.Fatal(err)
	}
	h := &appHarness{root: a.WindowContent(), size: image.Pt(960, 640)}
	if !a.useLibraryShell() {
		t.Skip("requires desktop library shell")
	}
	for _, width := range []int{960, 600} {
		h.size.X = width
		h.frame()
		filter := h.control(t, "Filter connections", semantic.Button)
		add := h.control(t, "Add connection", semantic.Button)
		h.control(t, "Settings", semantic.Button)
		if h.hasControl("Quit Mirage", semantic.Button) || h.hasControl("Close connection details", semantic.Button) {
			t.Fatal("unexpected extra close control in the library")
		}
		if add.Max.Y > filter.Min.Y || filter.Max.Y > 100 {
			t.Fatalf("misaligned controls: %v %v", add, filter)
		}
		h.click(t, "Select Office", semantic.Button)
		h.control(t, "Connect to Office", semantic.Button)
		h.click(t, "Hide sidebar", semantic.Button)
		h.control(t, "Connect to Office", semantic.Button)
		h.click(t, "Show sidebar", semantic.Button)
		h.control(t, "Select Office", semantic.Button)
	}
}

func TestDashboardPreviewTracksThumbnailAspect(t *testing.T) {
	for _, tc := range []struct{ window, thumb image.Point }{
		{image.Pt(1280, 840), image.Pt(480, 240)},
		{image.Pt(1194, 834), image.Pt(480, 360)},
		{image.Pt(834, 1194), image.Pt(480, 270)},
		{image.Pt(1024, 768), image.Pt(480, 800)},
	} {
		t.Run(fmt.Sprint(tc.window, tc.thumb), func(t *testing.T) {
			a := testApp(t)
			c, err := a.store.Put(connection.Profile{Name: "Studio", Host: "studio.invalid", Proto: connection.ProtocolMac})
			if err != nil {
				t.Fatal(err)
			}
			a.store.SaveThumbnail(c.ID, image.NewRGBA(image.Rectangle{Max: tc.thumb}))
			h := &appHarness{root: el.Root(a), size: tc.window}
			h.frame()
			r := h.control(t, "Open preview of Studio", semantic.Button)
			if want := r.Dx() * tc.thumb.Y / tc.thumb.X; r.Dy() < want-1 || r.Dy() > want+1 {
				t.Fatalf("preview %v has wrong aspect for %v", r, tc.thumb)
			}
			if !r.In(image.Rectangle{Max: tc.window}) || r.Dx() < 200 {
				t.Fatalf("preview clipped or too small: %v", r)
			}
			if tc.thumb.Y == 240 && r.Dx() != dashboardMaxWidth {
				t.Fatalf("wide preview did not fill dashboard: %v", r)
			}
		})
	}
}
