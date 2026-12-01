package ui

import (
	"image"
	"testing"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/store"
)

func TestPinnedKeyBarWorksWithoutOpeningSystemKeyboard(t *testing.T) {
	s, h := retentionHarness(t, 1)
	tapToolbarControl(t, h, "Numbers")
	tapToolbarControl(t, h, "Function keys")
	openDockMore(t, h)
	revealDockKey(t, h, "Keep key bar open")
	tapToolbarControl(t, h, "Keep key bar open")
	if !store.OpenAt(s.a.store.Directory()).Preferences().KeyBarPinned {
		t.Fatal("pin preference did not survive reopening the store")
	}
	tapToolbarControl(t, h, "Hide keyboard")
	h.size = image.Pt(1194, 834)
	h.frame()
	for _, size := range []image.Point{{1194, 834}, {834, 1194}, {390, 600}, {600, 280}} {
		h.size = size
		h.frame()
		dock := h.control(t, "Keyboard extensions", semantic.Unknown)
		buttonSize, _ := keyboardDockMetrics(float32(dock.Dx()))
		for _, label := range []string{"Keyboard", "Keyboard extensions toggle"} {
			if button := h.control(t, label, semantic.Button); !button.In(dock) || button.Dx() < 24 || button.Dy() != int(buttonSize) {
				t.Fatalf("%s is unreachable in %v: %v in %v", label, size, button, dock)
			}
		}
		if s.screen.keyboard || s.a.softwareKeyboardActive || h.router.TextInputState() == input.TextInputOpen {
			t.Fatal("pinned key bar reopened the system keyboard")
		}
		if !s.showMore {
			t.Fatal("hiding the system keyboard or resizing collapsed the chosen rows")
		}
	}
	h.size = image.Pt(1194, 834)
	h.frame()
	s.screen.input.(*recordedInput).q = nil
	tapToolbarControl(t, h, "Escape")
	if q := s.screen.input.(*recordedInput).q; len(q) != 2 || !q[0].down || q[1].down {
		t.Fatalf("pinned key did not reach the remote exactly once: %+v", q)
	}
	if s.screen.keyboard || h.router.TextInputState() == input.TextInputOpen {
		t.Fatal("pressing an extension key opened the system keyboard")
	}
	tapToolbarControl(t, h, "Keyboard")
	assertRemoteKeyboardOpen(t, s, h)
	tapToolbarControl(t, h, "Hide keyboard")
	h.control(t, "Keyboard extensions", semantic.Unknown)
	openDockMore(t, h)
	revealDockKey(t, h, "Keep key bar open")
	tapToolbarControl(t, h, "Keep key bar open")
	if hasSessionControl(h, "Keyboard extensions") || !hasSessionControl(h, "Keyboard") || store.OpenAt(s.a.store.Directory()).Preferences().KeyBarPinned {
		t.Fatal("unpin did not collapse the dock and clear its saved preference")
	}
}

func TestReconnectKeepsPinPreferenceButStartsCollapsed(t *testing.T) {
	previous, h := retentionHarness(t, 1)
	openDockMore(t, h)
	revealDockKey(t, h, "Keep key bar open")
	tapToolbarControl(t, h, "Keep key bar open")
	tapToolbarControl(t, h, "Hide keyboard")
	s, next := toolbarHarness(t, 1)
	s.restoreControls(previous)
	next.frame()
	next.control(t, "Keyboard", semantic.Button)
	if hasSessionControl(next, "Keyboard extensions") || !s.keyboardCollapsed {
		t.Fatal("reconnect reopened the pinned dock")
	}
	if !s.screen.keyBarPinned || s.screen.keyboard || next.router.TextInputState() == input.TextInputOpen {
		t.Fatal("reconnect lost the pinned dock or reopened the system keyboard")
	}
}
