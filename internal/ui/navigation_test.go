package ui

import (
	"fmt"
	"image"
	"reflect"
	"testing"
	"time"

	gioapp "github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/mirage/internal/connection"
)

func navigationHarness(t *testing.T, density int) (*App, *appHarness) {
	t.Helper()
	a := testApp(t)
	h := &appHarness{root: a.WindowContent(), size: image.Pt(390, 700).Mul(density),
		metric: unit.Metric{PxPerDp: float32(density), PxPerSp: float32(density)}}
	h.frame()
	return a, h
}

func navigationSwipe(h *appHarness, source pointer.Source, end pointer.Kind, points ...f32.Point) {
	for i, at := range points {
		kind := pointer.Move
		if i == 0 {
			kind = pointer.Press
		}
		if i == len(points)-1 {
			kind = end
		}
		buttons := pointer.Buttons(0)
		if source == pointer.Mouse && kind != pointer.Release {
			buttons = pointer.ButtonPrimary
		}
		h.router.Queue(pointer.Event{Kind: kind, Source: source, PointerID: 1,
			Position: at.Mul(h.metric.PxPerDp), Buttons: buttons, Time: time.Second + time.Duration(i)*40*time.Millisecond})
		h.frame()
	}
}

func TestEdgeBackNavigatesLocalPagesWithoutSaving(t *testing.T) {
	for _, density := range []int{1, 2, 3} {
		t.Run(fmt.Sprint(density), func(t *testing.T) {
			a, h := navigationHarness(t, density)
			a.openSettings()
			s := a.settings
			before := a.store.Preferences()
			s.prefs.Quality = connection.QualityClear
			s.privacy = true
			h.frame()
			swipe := func() {
				navigationSwipe(h, pointer.Touch, pointer.Release, f32.Pt(8, 240), f32.Pt(30, 242), f32.Pt(95, 244), f32.Pt(130, 244))
			}
			swipe()
			if a.settings != s || s.privacy || s.prefs.Quality != connection.QualityClear {
				t.Fatal("privacy swipe did not return to the existing settings page")
			}
			swipe()
			if a.settings != nil || !reflect.DeepEqual(a.store.Preferences(), before) {
				t.Fatal("settings swipe did not cancel unsaved preferences")
			}
			a.openEditor(connection.Profile{})
			h.frame()
			h.typeIn(t, "Name", "Unsaved connection")
			swipe()
			if a.editor != nil || len(a.store.List()) != 0 {
				t.Fatal("editor swipe saved or failed to cancel the draft")
			}
		})
	}
}

func TestEdgeBackRejectsOtherGestures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source pointer.Source
		end    pointer.Kind
		points []f32.Point
	}{
		{"short", pointer.Touch, pointer.Release, []f32.Point{{X: 8, Y: 250}, {X: 30, Y: 251}, {X: 50, Y: 251}}},
		{"vertical", pointer.Touch, pointer.Release, []f32.Point{{X: 8, Y: 300}, {X: 10, Y: 260}, {X: 100, Y: 200}}},
		{"diagonal", pointer.Touch, pointer.Release, []f32.Point{{X: 8, Y: 250}, {X: 30, Y: 280}, {X: 150, Y: 400}}},
		{"middle", pointer.Touch, pointer.Release, []f32.Point{{X: 100, Y: 250}, {X: 130, Y: 250}, {X: 240, Y: 250}}},
		{"reversed", pointer.Touch, pointer.Release, []f32.Point{{X: 8, Y: 250}, {X: 50, Y: 250}, {X: 130, Y: 250}, {X: 20, Y: 250}}},
		{"cancelled", pointer.Touch, pointer.Cancel, []f32.Point{{X: 8, Y: 250}, {X: 30, Y: 250}, {X: 130, Y: 250}}},
		{"mouse", pointer.Mouse, pointer.Release, []f32.Point{{X: 8, Y: 250}, {X: 30, Y: 250}, {X: 130, Y: 250}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, h := navigationHarness(t, 2)
			a.openSettings()
			s := a.settings
			h.frame()
			navigationSwipe(h, tc.source, tc.end, tc.points...)
			if a.settings != s {
				t.Fatal("non-navigation gesture dismissed settings")
			}
		})
	}
}

func TestSystemBackClosesOnlyTopLayerWithTextFieldFocused(t *testing.T) {
	a, h := navigationHarness(t, 2)
	a.openSettings()
	s := a.settings
	a.tunnelImport = newTunnelImport(a, "")
	h.frame()
	h.click(t, "Configuration", semantic.Editor)
	h.router.Queue(key.Event{Name: key.NameBack, State: key.Press})
	h.frame()
	if a.tunnelImport != nil || a.settings != s {
		t.Fatal("system back did not close only the top import dialog")
	}
	s.privacy = true
	h.frame()
	h.router.Queue(key.Event{Name: key.NameBack})
	h.frame()
	if a.settings != s || s.privacy {
		t.Fatal("system back skipped the privacy page's parent")
	}
	h.router.Queue(key.Event{Name: key.NameBack})
	h.frame()
	if a.settings != nil {
		t.Fatal("system back did not leave settings")
	}
}

func TestNavigationDoesNotInterceptSessionGestures(t *testing.T) {
	s, h := toolbarHarness(t, 2)
	h.root = s.a.WindowContent()
	h.size = image.Pt(390, 700).Mul(2)
	h.frame()
	navigationSwipe(h, pointer.Touch, pointer.Release, f32.Pt(8, 250), f32.Pt(40, 250), f32.Pt(130, 250))
	if s.a.sess != s || len(s.screen.input.(*recordedInput).q) == 0 {
		t.Fatal("local back handler intercepted a remote session gesture")
	}
}

func TestEdgeBackStartsOutsideLeftSafeInset(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	content := a.WindowContent()
	h := &appHarness{}
	frame := func() {
		for range 3 {
			content.Layout(gioapp.NewContext(&h.ops, gioapp.FrameEvent{
				Now: time.Now(), Size: image.Pt(478, 700), Source: h.router.Source(),
				Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Insets: gioapp.Insets{Left: 44, Right: 44, Top: 24, Bottom: 20},
			}))
			h.router.Frame(&h.ops)
		}
	}
	frame()
	for i, x := range []float32{4, 30, 80, 130} {
		kind := pointer.Move
		if i == 0 {
			kind = pointer.Press
		} else if i == 3 {
			kind = pointer.Release
		}
		h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(x, 240)})
		frame()
	}
	if a.settings != nil {
		t.Fatal("physical screen edge outside the safe inset did not navigate back")
	}
}

func TestEdgeBackRejectsMultipleFingersAndPageChanges(t *testing.T) {
	for _, changePage := range []bool{false, true} {
		a, h := navigationHarness(t, 1)
		a.openSettings()
		s := a.settings
		h.frame()
		h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(8, 250)})
		h.frame()
		if changePage {
			s.privacy = true
		} else {
			h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 2, Position: f32.Pt(60, 250)})
		}
		h.frame()
		h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(130, 250)})
		h.frame()
		h.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(150, 250)})
		h.frame()
		if a.settings != s || s.privacy != changePage {
			t.Fatal("multi-finger or stale gesture navigated to another page")
		}
	}
}
