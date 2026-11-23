package ui

import (
	"image/color"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"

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
	check := func(name string, want color.NRGBA) {
		t.Helper()
		bounds := harness.control(t, name, semantic.Button)
		pixels := snapshotHarness(t, harness)
		got := color.NRGBAModel.Convert(pixels.At(bounds.Min.X+1, bounds.Min.Y+bounds.Dy()/2)).(color.NRGBA)
		if !sameFill(got, want) {
			t.Fatalf("%s changed its resting appearance on focus: got %v want %v", name, got, want)
		}
	}
	next := func() {
		harness.router.MoveFocus(key.FocusForward)
		harness.frame()
	}
	activate := func(name key.Name) {
		harness.router.Queue(key.Event{Name: name, State: key.Press}, key.Event{Name: name, State: key.Release})
		harness.frame()
	}
	// Start at the quality group; appearance and terminal groups precede it.
	body := harness.control(t, "Settings content", semantic.Unknown)
	scrollBody := func(dy float32) {
		at := f32.Pt(float32(body.Min.X+20), float32(body.Min.Y+20))
		harness.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, dy)})
		harness.frame()
	}
	scrollBody(120)
	harness.click(t, "Auto", semantic.Button)
	check("Auto", colInk)
	next()
	check("Fast", colField)
	activate(key.NameReturn)
	if a.settings.prefs.Quality != connection.QualitySmooth {
		t.Fatal("removing the focus outline disabled keyboard activation")
	}
	check("Fast", colInk)
	next()
	check("Lossless", colField)
	next()
	bounds := harness.control(t, "", semantic.Switch)
	pixels := snapshotHarness(t, harness)
	if got := color.NRGBAModel.Convert(pixels.At(bounds.Min.X-2, bounds.Min.Y+bounds.Dy()/2)).(color.NRGBA); !sameFill(got, colSurface) {
		t.Fatalf("clipboard switch has an outer focus ring: %v", got)
	}
	clipboard := a.settings.clip.Value()
	activate(key.NameSpace)
	if a.settings.clip.Value() == clipboard {
		t.Fatal("removing the switch ring disabled keyboard activation")
	}
	next()
	check("Paste Configuration", theme.Subtle)
	// The added groups make the settings body scrollable.
	scrollBody(220)
	next()
	check("Privacy Policy", theme.Subtle)
	next()
	check("Cancel", theme.Subtle)
	next()
	check("Save", theme.Primary)
	activate(key.NameReturn)
	if a.settings != nil || a.store.Preferences().Quality != connection.QualitySmooth {
		t.Fatal("keyboard save failed after removing focus outlines")
	}
}

func TestDeleteDialogHasNoFocusOutline(t *testing.T) {
	a := testApp(t)
	a.deleting = &connection.Profile{Name: "Studio Mac"}
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	for _, name := range []string{"Cancel", "Delete"} {
		bounds := harness.control(t, name, semantic.Button)
		pixels := snapshotHarness(t, harness)
		want := theme.Subtle
		if name == "Delete" {
			want = theme.Primary
		}
		if got := color.NRGBAModel.Convert(pixels.At(bounds.Min.X+1, bounds.Min.Y+bounds.Dy()/2)).(color.NRGBA); !sameFill(got, want) {
			t.Fatalf("%s has a focus outline: got %v want %v", name, got, want)
		}
		harness.router.MoveFocus(key.FocusForward)
		harness.frame()
	}
}
