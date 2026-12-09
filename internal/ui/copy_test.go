package ui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
)

func TestEnglishConnectionControlsFit(t *testing.T) {
	for _, size := range []image.Point{image.Pt(1194, 834), image.Pt(834, 1194), image.Pt(390, 844)} {
		t.Run(fmt.Sprintf("%dx%d", size.X, size.Y), func(t *testing.T) {
			a := testApp(t)
			harness := &appHarness{root: el.Root(a), size: size}
			harness.frame()
			check := func(name string, class semantic.ClassOp) {
				t.Helper()
				bounds := harness.control(t, name, class)
				if !bounds.In(image.Rectangle{Max: size}) {
					t.Fatalf("%q outside viewport: %v", name, bounds)
				}
			}
			harness.openLibraryMenu(t)
			check("New Connection", semantic.Button)
			harness.newConnection(t)
			for _, label := range []string{"Cancel", "Save", "Save & Connect", "Mac", "Linux", "Windows"} {
				check(label, semantic.Button)
			}
			harness.click(t, "Save", semantic.Button)
			if a.editor.err != "Enter a hostname or IP address." {
				t.Fatalf("unexpected validation message: %q", a.editor.err)
			}
			harness.click(t, "Cancel", semantic.Button)
			a.openSettings()
			harness.frame()
			check("Close settings", semantic.Button)
			harness.revealControl(t, "Settings content", "Display & Quality", semantic.Button)
			harness.click(t, "Display & Quality", semantic.Button)
			for _, label := range []string{"Auto", "Fast", "Lossless"} {
				check(label, semantic.Button)
			}
			harness.click(t, "Lossless", semantic.Button)
			harness.click(t, "Back to Settings", semantic.Button)
			harness.click(t, "Close settings", semantic.Button)
			if a.store.Preferences().Quality != connection.QualityClear {
				t.Fatal("English quality label changed the stored quality value")
			}
		})
	}
}

func TestSinceText(t *testing.T) {
	for _, test := range []struct {
		elapsed time.Duration
		want    string
	}{
		{10 * time.Second, "Just now"},
		{time.Minute, "1m ago"},
		{2 * time.Minute, "2m ago"},
		{time.Hour, "1h ago"},
		{2 * time.Hour, "2h ago"},
		{24 * time.Hour, "1d ago"},
		{48 * time.Hour, "2d ago"},
	} {
		if got := sinceText(time.Now().Add(-test.elapsed)); got != test.want {
			t.Errorf("sinceText(%v ago) = %q, want %q", test.elapsed, got, test.want)
		}
	}
}
