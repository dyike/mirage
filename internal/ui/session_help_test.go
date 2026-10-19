package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
)

func TestConnectionIntroIsBriefDismissibleAndClearOfCornerControls(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.started, s.hideBar, s.barEdge = time.Now(), true, toolbarRight
	h.frame()
	intro := h.control(t, "Connection quick tips", semantic.Unknown)
	for _, label := range []string{"Show toolbar", "Show connection information", "Keyboard"} {
		if intro.Overlaps(h.control(t, label, semantic.Button)) {
			t.Fatalf("intro obscures %s", label)
		}
	}
	if s.introVisible(s.started.Add(9 * time.Second)) {
		t.Fatal("intro does not expire")
	}
	tapToolbarControl(t, h, "Dismiss connection tips")
	if hasSessionControl(h, "Connection quick tips") {
		t.Fatal("intro did not dismiss")
	}
	if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
		t.Fatalf("intro controls sent remote input: %+v", q)
	}
}

func TestControlsGuideCanBeReopenedAndPreservesKeyboard(t *testing.T) {
	s, h := retentionHarness(t, 1)
	s.started = time.Now()
	h.frame()
	if hasSessionControl(h, "Connection quick tips") {
		t.Fatal("intro obscures active keyboard viewport")
	}
	for range 2 {
		tapToolbarControl(t, h, "Show connection information")
		tapToolbarControl(t, h, "Controls and gestures")
		guide := h.control(t, "Session controls guide", semantic.Unknown)
		if !guide.In(image.Rect(0, 0, 1194, 430-int(s.keyBarHeight()))) || !s.showHelp || s.showInfo {
			t.Fatalf("guide escaped available viewport or overlapped info: %v", guide)
		}
		assertRemoteKeyboardOpen(t, s, h)
		tapToolbarControl(t, h, "Close controls guide")
		assertRemoteKeyboardOpen(t, s, h)
	}
	if q := s.screen.input.(*recordedInput).q; len(q) != 0 {
		t.Fatalf("guide interactions sent remote input: %+v", q)
	}
}
