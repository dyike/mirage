package ui

import (
	"image/color"
	"runtime"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
)

// sameFill reports whether a rendered pixel carries the intended palette fill.
// Fills are drawn with rounded, antialiased geometry and go through the
// renderer's colour rounding, so a single sample can sit a shade away from the
// exact palette value. A real focus ring differs by far more than this.
func sameFill(got, want color.NRGBA) bool {
	closeness := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	const tolerance = 3
	return closeness(got.R, want.R) <= tolerance && closeness(got.G, want.G) <= tolerance &&
		closeness(got.B, want.B) <= tolerance && got.A == want.A
}

func TestSettingsChoiceFillsRemainStableOnFocus(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	sampleEdge := func(name string) color.NRGBA {
		t.Helper()
		harness.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(1, 1)})
		harness.frame()
		bounds := harness.control(t, name, semantic.Button)
		pixels := snapshotHarness(t, harness)
		return color.NRGBAModel.Convert(pixels.At(bounds.Min.X+1, bounds.Min.Y+bounds.Dy()/2)).(color.NRGBA)
	}
	next := func() {
		harness.router.MoveFocus(key.FocusForward)
		harness.frame()
	}
	activate := func(name key.Name) {
		harness.router.Queue(key.Event{Name: name, State: key.Press}, key.Event{Name: name, State: key.Release})
		harness.frame()
	}
	// Quality choices live behind Display & Quality.
	harness.revealControl(t, "Settings content", "Display & Quality", semantic.Button)
	harness.click(t, "Display & Quality", semantic.Button)
	choices := []string{"Auto", "Fast", "Lossless"}
	resting := map[string]color.NRGBA{}
	for _, name := range choices {
		resting[name] = sampleEdge(name)
	}
	// Walking focus through the sheet must never draw a ring on a choice.
	for range 6 {
		next()
		for _, name := range choices {
			if got := sampleEdge(name); !sameFill(got, resting[name]) {
				t.Fatalf("%s changed its resting appearance on focus: got %v want %v", name, got, resting[name])
			}
		}
	}
	// Keyboard activation still works without the outline.
	harness.click(t, "Auto", semantic.Button)
	harness.router.MoveFocus(key.FocusForward)
	harness.frame()
	activate(key.NameReturn)
	if a.settings.prefs.Quality != connection.QualitySmooth {
		t.Fatal("removing the focus outline disabled keyboard activation")
	}
	harness.click(t, "Back to Settings", semantic.Button)
	// Fixed sheet actions keep their fill while focused too.
	harness.scrollBodyBy(t, "Settings content", 10000)
	for _, name := range []string{"Privacy Policy", "Close settings"} {
		resting := sampleEdge(name)
		next()
		if got := sampleEdge(name); !sameFill(got, resting) {
			t.Fatalf("%s changed its resting appearance on focus: got %v want %v", name, got, resting)
		}
	}
}

func TestDeleteDialogHasNoFocusOutline(t *testing.T) {
	a := testApp(t)
	a.deleting = &connection.Profile{Name: "Studio Mac"}
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	sample := func(name string) color.NRGBA {
		bounds := harness.control(t, name, semantic.Button)
		pixels := snapshotHarness(t, harness)
		return color.NRGBAModel.Convert(pixels.At(bounds.Min.X+1, bounds.Min.Y+bounds.Dy()/2)).(color.NRGBA)
	}
	resting := map[string]color.NRGBA{
		"Cancel": sample("Cancel"),
		"Delete": sample("Delete"),
	}
	for _, name := range []string{"Cancel", "Delete"} {
		harness.router.MoveFocus(key.FocusForward)
		harness.frame()
		if got := sample(name); !sameFill(got, resting[name]) {
			t.Fatalf("%s has a focus outline: got %v want %v", name, got, resting[name])
		}
	}
}

func TestDesktopSheetButtonHasSingleSurface(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("flat desktop sheet buttons")
	}
	a := testApp(t)
	a.desktop = true
	a.openSettings()
	h := &appHarness{root: a.WindowContent()}
	now := time.Now()
	for _, appearance := range []string{"light", "dark"} {
		a.settings.prefs.Appearance = appearance
		now = now.Add(time.Second)
		h.frameAt(now)
		h.frameAt(now.Add(500 * time.Millisecond))
		for _, hover := range []bool{false, true} {
			b := h.control(t, "Close settings", semantic.Button)
			p := f32.Pt(1, 1)
			if hover {
				p = f32.Pt(float32(b.Min.X+b.Dx()/2), float32(b.Min.Y+b.Dy()/2))
			}
			h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: p})
			now = now.Add(time.Second)
			h.frameAt(now)
			h.frameAt(now.Add(500 * time.Millisecond))
			img := snapshotHarness(t, h)
			want := colField
			if hover {
				want = colLine
			}
			// Sample from the inside edge toward the glyph, avoiding antialiasing.
			for dx := 1; dx <= 6; dx++ {
				got := color.NRGBAModel.Convert(img.At(b.Min.X+dx, b.Min.Y+b.Dy()/2)).(color.NRGBA)
				if !sameFill(got, want) {
					t.Fatalf("%s hover=%v edge+%d: got %v, want %v", appearance, hover, dx, got, want)
				}
			}
		}
	}
}
