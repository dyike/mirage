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
)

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
