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
	for _, label := range []string{"Show toolbar", "Keyboard"} {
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

func TestControlsGuideFitsResizedKeyboardViewport(t *testing.T) {
	for _, density := range []int{1, 2} {
		s, h := retentionHarness(t, density)
		s.showNumbers, s.showFn, s.showHelp = true, true, true
		for _, size := range []image.Point{{640, 210}, {640, 160}, {390, 360}} {
			h.size = size.Mul(density)
			h.frame()
			guide := h.control(t, "Session controls guide", semantic.Unknown)
			dock := h.control(t, "Keyboard extensions", semantic.Unknown)
			close := h.control(t, "Close controls guide", semantic.Button)
			if !guide.In(image.Rectangle{Max: h.size}) || guide.Overlaps(dock) || !close.In(guide) {
				t.Fatalf("guide obstructs dock or loses close control: guide=%v dock=%v close=%v", guide, dock, close)
			}
			assertRemoteKeyboardOpen(t, s, h)
		}
		tapToolbarControl(t, h, "Close controls guide")
		if s.showHelp {
			t.Fatal("guide close control is not reachable")
		}
	}
}
