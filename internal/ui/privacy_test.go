package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
)

func TestPrivacyPolicyReturnsToSettings(t *testing.T) {
	for _, size := range []image.Point{{320, 480}, {390, 700}, {1280, 840}} {
		t.Run(size.String(), func(t *testing.T) {
		a := testApp(t)
		a.openSettings()
		settings := a.settings
		h := &appHarness{root: el.Root(a), size: size}
		h.frame()
		// Quality lives behind Display & Quality and persists as soon as it changes.
		h.revealControl(t, "Settings content", "Display & Quality", semantic.Button)
		h.click(t, "Display & Quality", semantic.Button)
		h.click(t, "Fast", semantic.Button)
		h.click(t, "Back to Settings", semantic.Button)
		if settings.prefs.Quality != connection.QualitySmooth {
			t.Fatal("quality choice did not persist")
		}
		// Scroll to the end so the About row is clear of the fixed header.
		h.scrollBodyBy(t, "Settings content", 10000)
		h.click(t, "Privacy Policy", semantic.Button)
		back := h.control(t, "Back to Settings", semantic.Button)
		if !back.In(image.Rectangle{Max: size}) {
			t.Fatalf("privacy return button is outside viewport %v: %v", size, back)
		}
		h.scrollBodyBy(t, "Privacy policy content", 10000)
		if h.control(t, "Back to Settings", semantic.Button) != back {
			t.Fatal("scrolling policy moved the return button")
		}
		h.click(t, "Back to Settings", semantic.Button)
		if a.settings != settings || settings.privacy {
			t.Fatal("returning from policy replaced or closed settings")
		}
		h.click(t, "Close settings", semantic.Button)
		if a.settings != nil || a.store.Preferences().Quality != connection.QualitySmooth {
			t.Fatal("settings could not be closed after reading the privacy policy")
		}
		})
	}
}
