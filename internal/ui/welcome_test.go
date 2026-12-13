package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/store"
)

func TestWelcomeProtocolChoices(t *testing.T) {
	for label, proto := range map[string]string{"Mac": connection.ProtocolMac, "Windows": connection.ProtocolRDP, "Linux": connection.ProtocolVNC, "SSH": connection.ProtocolSSH} {
		t.Run(label, func(t *testing.T) {
			a := testApp(t)
			a.Start()
			if !a.welcome || a.scanning {
				t.Fatal("expected welcome before local discovery")
			}
			h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
			h.frame()
			h.click(t, label, semantic.Button)
			if a.welcome || a.editor == nil || a.editor.c.Proto != proto || a.editor.adaptive.Value() != a.editor.c.SupportsAdaptiveDisplay() || !a.editor.clip.Value() {
				t.Fatalf("incorrect setup for %s", label)
			}
			if !store.OpenAt(a.store.Directory()).PreferencesSnapshot().WelcomeSeen {
				t.Fatal("welcome was not persisted")
			}
		})
	}
}

func TestWelcomeSkipAndReplay(t *testing.T) {
	a := testApp(t)
	a.Start()
	h := &appHarness{root: el.Root(a), size: image.Pt(834, 1194)}
	h.frame()
	h.click(t, "Skip for Now", semantic.Button)
	if a.welcome || !store.OpenAt(a.store.Directory()).PreferencesSnapshot().WelcomeSeen {
		t.Fatal("skip did not persist")
	}
	a.openSettings()
	h.frame()
	revealControl(t, h, "Settings content", "Welcome to Mirage", semantic.Button)
	h.click(t, "Welcome to Mirage", semantic.Button)
	if !a.welcome || a.settings != nil {
		t.Fatal("welcome did not reopen from settings")
	}
	_, back := a.backDestination()
	if back == nil {
		t.Fatal("missing back action")
	}
	back()
	if a.welcome {
		t.Fatal("back did not leave welcome")
	}
}

func TestWelcomeLayout(t *testing.T) {
	for _, size := range []image.Point{{375, 615}, {390, 844}, {834, 1194}, {844, 390}, {600, 344}, {1280, 784}} {
		t.Run(size.String(), func(t *testing.T) {
			a := testApp(t)
			a.desktop = size.X == 600 || size.X == 1280
			a.Start()
			h := &appHarness{root: el.Root(a), size: size}
			h.frame()
			var previous []image.Rectangle
			for _, label := range []string{"Mac", "Windows", "Linux", "SSH", "Find Nearby Computers", "Skip for Now"} {
				b := h.control(t, label, semantic.Button)
				if !b.In(image.Rectangle{Max: size}) || b.Dy() < 44 {
					t.Fatalf("%s clipped or too small: %v", label, b)
				}
				for _, other := range previous {
					if other.Overlaps(b) {
						t.Fatalf("%s overlaps: %v and %v", label, b, other)
					}
				}
				previous = append(previous, b)
			}
			h.router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
			h.frame()
			if a.welcome {
				t.Fatal("escape did not close welcome")
			}
		})
	}
}

func TestWelcomeTourNavigation(t *testing.T) {
	a := testApp(t)
	a.Start()
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()
	actions := h.control(t, "Find Nearby Computers", semantic.Button)
	check := func(index int) {
		t.Helper()
		if !a.welcome || a.tour.page != index || a.scanning || a.store.PreferencesSnapshot().WelcomeSeen {
			t.Fatalf("expected preview %d without connecting or finishing, got %+v", index, a.tour)
		}
		if got := h.control(t, "Find Nearby Computers", semantic.Button); got != actions {
			t.Fatalf("action moved from %v to %v", actions, got)
		}
	}
	check(0)
	h.click(t, "Next feature", semantic.Button)
	check(1)
	h.router.Queue(key.Event{Name: key.NameRightArrow, State: key.Press})
	h.frame()
	check(2)
	h.click(t, "Next feature", semantic.Button)
	check(0)
	h.click(t, "Previous feature", semantic.Button)
	check(2)
	h.click(t, "Skip for Now", semantic.Button)
	if a.welcome || a.tour != (welcomeTour{}) {
		t.Fatal("tour should reset on exit")
	}
}

func TestWelcomeTourSwipe(t *testing.T) {
	var tour welcomeTour
	for _, tc := range []struct {
		dx     float32
		cancel bool
		want   int
	}{{-20, false, 0}, {-100, true, 0}, {-90, false, 1}, {85, false, 0}} {
		tour.drag(el.DragEvent{Kind: el.DragStart, X: 150})
		tour.drag(el.DragEvent{Kind: el.DragEnd, X: 150 + tc.dx, Canceled: tc.cancel})
		if tour.page != tc.want {
			t.Fatalf("swipe %+v changed to page %d", tc, tour.page)
		}
	}
}
