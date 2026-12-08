package ui

import (
	"image/color"
	"testing"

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
	check := func(name string, want color.NRGBA) {
		t.Helper()
		got := sampleEdge(name)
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
	selectedEdge := sampleEdge("Auto")
	unselectedEdge := sampleEdge("Fast")
	harness.click(t, "Auto", semantic.Button)
	check("Auto", selectedEdge)
	next()
	check("Fast", unselectedEdge)
	activate(key.NameReturn)
	if a.settings.prefs.Quality != connection.QualitySmooth {
		t.Fatal("removing the focus outline disabled keyboard activation")
	}
	check("Fast", selectedEdge)
	next()
	check("Lossless", unselectedEdge)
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
	pasteEdge := sampleEdge("Paste Configuration")
	next()
	check("Paste Configuration", pasteEdge)
	// The added groups make the settings body scrollable.
	scrollBody(220)
	privacyEdge := sampleEdge("Privacy Policy")
	cancelEdge := sampleEdge("Cancel")
	saveEdge := sampleEdge("Save")
	next()
	check("Privacy Policy", privacyEdge)
	next()
	check("Cancel", cancelEdge)
	next()
	check("Save", saveEdge)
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
