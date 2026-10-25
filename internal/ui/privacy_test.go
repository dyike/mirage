package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
)

func TestPrivacyPolicyReturnsToUnsavedSettings(t *testing.T) {
	for _, size := range []image.Point{{320, 480}, {390, 700}, {1280, 840}} {
		a := testApp(t)
		a.openSettings()
		settings := a.settings
		h := &appHarness{root: el.Root(a), size: size}
		h.frame()
		h.click(t, "Fast", semantic.Button)
		scrollBottom := func(name string) {
			bounds := h.control(t, name, semantic.Unknown)
			h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse,
				Position: f32.Pt(float32(bounds.Min.X+bounds.Dx()/2), float32(bounds.Min.Y+bounds.Dy()/2)), Scroll: f32.Pt(0, 10000)})
			h.frame()
		}
		scrollBottom("Settings content")
		h.click(t, "Privacy Policy", semantic.Button)
		back := h.control(t, "Back to Settings", semantic.Button)
		if !back.In(image.Rectangle{Max: size}) {
			t.Fatalf("privacy return button is outside viewport %v: %v", size, back)
		}
		scrollBottom("Privacy policy content")
		if h.control(t, "Back to Settings", semantic.Button) != back {
			t.Fatal("scrolling policy moved the return button")
		}
		h.click(t, "Back to Settings", semantic.Button)
		if a.settings != settings || settings.privacy || settings.prefs.Quality != connection.QualitySmooth {
			t.Fatal("returning from policy replaced or closed settings")
		}
		h.click(t, "Save", semantic.Button)
		if a.settings != nil || a.store.Preferences().Quality != connection.QualitySmooth {
			t.Fatal("settings could not be saved after reading privacy policy")
		}
	}
}
