package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

func TestSidebarCollapsesRestoresAndRemembersPreference(t *testing.T) {
	for _, width := range []int{834, 1194} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := testApp(t)
			profile, err := a.store.Put(connection.Profile{Name: "Studio Mac", Host: "studio.local", Proto: connection.ProtocolMac})
			if err != nil {
				t.Fatal(err)
			}
			a.store.SaveThumbnail(profile.ID, image.NewRGBA(image.Rect(0, 0, 1920, 1080)))
			h := &appHarness{root: el.Root(a), size: image.Pt(width, 834)}
			h.frame()
			before := h.control(t, "Search connections", semantic.Editor)
			h.click(t, "Hide sidebar", semantic.Button)
			if a.lib.sidebarVisible(float32(width)) || !a.store.Preferences().SidebarCollapsed {
				t.Fatal("sidebar remained expanded")
			}
			after := h.control(t, "Search connections", semantic.Editor)
			if after.Dx() <= before.Dx() || after.Min.X >= 264 {
				t.Fatalf("collapsed content did not use the released width: before=%v after=%v", before, after)
			}
			h.click(t, "Favorites", semantic.Button)
			if a.lib.section != "favorites" {
				t.Fatal("collapsing the sidebar lost navigation")
			}
			h.click(t, "All", semantic.Button)
			for _, label := range []string{"Show sidebar", "New Connection", "Settings", "Grid view", "Options for Studio Mac"} {
				bounds := h.control(t, label, semantic.Button)
				if !bounds.In(image.Rect(0, 0, width, 834)) {
					t.Fatalf("collapsed control %q is outside the viewport: %v", label, bounds)
				}
			}
			preview := h.control(t, "Preview of Studio Mac", semantic.Unknown)
			if preview.Dx() > 360 {
				t.Fatalf("collapsed grid stretched its thumbnails: %v", preview)
			}
			reopened := store.OpenAt(a.store.Directory())
			if !reopened.Preferences().SidebarCollapsed {
				t.Fatal("sidebar preference did not survive reopening the store")
			}
			// Compact windows retain navigation without changing the saved
			// tablet/desktop sidebar preference when resized back and forth.
			h.size.X = 600
			h.frame()
			h.control(t, "New Connection", semantic.Button)
			h.control(t, "Settings", semantic.Button)
			h.size.X = width
			h.frame()
			h.click(t, "Show sidebar", semantic.Button)
			if !a.lib.sidebarVisible(float32(width)) || a.store.Preferences().SidebarCollapsed {
				t.Fatal("sidebar did not restore")
			}
			if restored := h.control(t, "Search connections", semantic.Editor); restored != before {
				t.Fatalf("sidebar did not restore its geometry: before=%v restored=%v", before, restored)
			}
		})
	}
}

func TestSidebarToggleAlignsWithBrandAndTitleIsBelowControls(t *testing.T) {
	for _, width := range []int{834, 1194} {
		a := testApp(t)
		h := &appHarness{root: el.Root(a), size: image.Pt(width, 834)}
		h.frame()
		brand := h.control(t, "Mirage sidebar header", semantic.Unknown)
		toggle := h.control(t, "Hide sidebar", semantic.Button)
		if brand.Min.Y+brand.Dy()/2 != toggle.Min.Y+toggle.Dy()/2 {
			t.Fatalf("width=%d: brand and toggle do not share a centreline: brand=%v toggle=%v", width, brand, toggle)
		}
		checkTitle := func() {
			t.Helper()
			title := h.control(t, "Connection section title", semantic.Unknown)
			actions := h.control(t, "New Connection", semantic.Button)
			if title.Min.Y <= toggle.Max.Y || title.Min.Y <= actions.Max.Y {
				t.Fatalf("title is alongside controls rather than below them: title=%v toggle=%v action=%v", title, toggle, actions)
			}
		}
		checkTitle()
		h.click(t, "Hide sidebar", semantic.Button)
		toggle = h.control(t, "Show sidebar", semantic.Button)
		checkTitle()
	}
}

func TestLibraryThumbnailStaysWithinGrid(t *testing.T) {
	for _, size := range []image.Point{image.Pt(834, 1194), image.Pt(1194, 834), image.Pt(1512, 982), image.Pt(2560, 1440)} {
		for _, scale := range []int{1, 2} {
			t.Run(fmt.Sprintf("%dx%d@%dx", size.X, size.Y, scale), func(t *testing.T) {
				a := testApp(t)
				profile, err := a.store.Put(connection.Profile{Name: "Studio Mac", Host: "studio.local", Proto: connection.ProtocolMac, LastUsed: time.Now()})
				if err != nil {
					t.Fatal(err)
				}
				a.lib.section = "recent"
				pixels := size.Mul(scale)
				harness := &appHarness{root: el.Root(a), size: image.Pt(1194, 834).Mul(scale), metric: unit.Metric{PxPerDp: float32(scale), PxPerSp: float32(scale)}}
				harness.frame()
				harness.size = pixels
				harness.frame()
				before := harness.control(t, "Options for Studio Mac", semantic.Button)
				a.store.SaveThumbnail(profile.ID, image.NewRGBA(image.Rect(0, 0, 1920, 1080)))
				harness.frame()
				after := harness.control(t, "Options for Studio Mac", semantic.Button)
				if before != after {
					t.Errorf("thumbnail changed card layout: before=%v after=%v", before, after)
				}
				for _, label := range []string{"New Connection", "Settings", "Options for Studio Mac"} {
					bounds := harness.control(t, label, semantic.Button)
					if !bounds.In(image.Rectangle{Max: pixels}) {
						t.Errorf("%q outside viewport: %v", label, bounds)
					}
				}
				preview := harness.control(t, "Preview of Studio Mac", semantic.Unknown)
				if preview.Dx() > 360*scale {
					t.Errorf("preview stretched beyond card width: %v", preview)
				}
			})
		}
	}
}

func TestThumbnailShowsWholeDesktop(t *testing.T) {
	a := testApp(t)
	profile, err := a.store.Put(connection.Profile{Name: "Wide Desktop", Host: "wide.local", Proto: connection.ProtocolVNC})
	if err != nil {
		t.Fatal(err)
	}
	thumb := image.NewRGBA(image.Rect(0, 0, 480, 135))
	draw.Draw(thumb, thumb.Bounds(), image.NewUniform(color.RGBA{G: 180, A: 255}), image.Point{}, draw.Src)
	draw.Draw(thumb, image.Rect(0, 0, 80, 135), image.NewUniform(color.RGBA{R: 220, A: 255}), image.Point{}, draw.Src)
	draw.Draw(thumb, image.Rect(400, 0, 480, 135), image.NewUniform(color.RGBA{B: 220, A: 255}), image.Point{}, draw.Src)
	a.store.SaveThumbnail(profile.ID, thumb)
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	bounds := harness.control(t, "Preview of Wide Desktop", semantic.Unknown)
	pixels := snapshotHarness(t, harness)
	left := pixels.RGBAAt(bounds.Min.X+bounds.Dx()/12, bounds.Min.Y+bounds.Dy()/2)
	right := pixels.RGBAAt(bounds.Max.X-bounds.Dx()/12, bounds.Min.Y+bounds.Dy()/2)
	if left.R < 180 || left.G > 50 || right.B < 180 || right.G > 50 {
		t.Fatalf("desktop edges were cropped from preview: left=%v right=%v bounds=%v", left, right, bounds)
	}
}
