package ui

import (
	"fmt"
	"image"
	"image/color"
	"testing"
	"time"

	gioapp "github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

func TestLibraryScrollKeepsTitleAndActionsFixed(t *testing.T) {
	for _, size := range []image.Point{{320, 600}, {390, 700}, {834, 600}} {
		for _, density := range []int{1, 2} {
			t.Run(fmt.Sprintf("%v/%dx", size, density), func(t *testing.T) {
				a := testApp(t)
				a.lib.section = "recent"
				for i := range 12 {
					if _, err := a.store.Put(connection.Profile{Name: fmt.Sprintf("Fixture %02d", i), Host: "unused.invalid", LastUsed: time.Now().Add(time.Duration(-i) * time.Minute)}); err != nil {
						t.Fatal(err)
					}
				}
				h := &appHarness{root: el.Root(a), size: size.Mul(density), metric: unit.Metric{PxPerDp: float32(density), PxPerSp: float32(density)}}
				h.frame()
				fixed := map[string]image.Rectangle{}
				for _, name := range []string{"New Connection", "Settings"} {
					fixed[name] = h.control(t, name, semantic.Button)
				}
				title := h.control(t, "Connection section title", semantic.Unknown)
				body := h.control(t, "Connection list", semantic.Unknown)
				at := f32.Pt(float32(body.Min.X+body.Dx()/2), float32(body.Min.Y+body.Dy()/2))
				h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, 10000)})
				h.frame()
				last := h.control(t, "Connect to Fixture 11", semantic.Button)
				if !last.In(body) {
					t.Fatalf("connection list did not scroll to its final card: %v in %v", last, body)
				}
				for name, before := range fixed {
					if after := h.control(t, name, semantic.Button); after != before {
						t.Fatalf("%s moved with the list: before=%v after=%v", name, before, after)
					}
				}
				if after := h.control(t, "Connection section title", semantic.Unknown); after != title {
					t.Fatalf("title scrolled out of place: %v -> %v", title, after)
				}
				// Scrolling over the header must not scroll the list beneath it.
				at = f32.Pt(float32(title.Min.X+4), float32(title.Min.Y+title.Dy()/2))
				h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, -10000)})
				h.frame()
				if after := h.control(t, "Connect to Fixture 11", semantic.Button); after != last {
					t.Fatalf("header scroll reached the content: %v -> %v", last, after)
				}
			})
		}
	}
}

func TestSettingsScrollKeepsTitleAndSaveReachable(t *testing.T) {
	for _, size := range []image.Point{{320, 480}, {390, 700}, {720, 360}} {
		a := testApp(t)
		a.openSettings()
		h := &appHarness{root: el.Root(a), size: size}
		h.frame()
		header := h.control(t, "Settings header", semantic.Unknown)
		actions := h.control(t, "Settings actions", semantic.Unknown)
		body := h.control(t, "Settings content", semantic.Unknown)
		if header.Overlaps(body) || actions.Overlaps(body) || !actions.In(image.Rectangle{Max: size}) {
			t.Fatalf("settings content overlaps fixed controls: header=%v body=%v actions=%v", header, body, actions)
		}
		at := f32.Pt(float32(body.Min.X+body.Dx()/2), float32(body.Min.Y+body.Dy()/2))
		for i, delta := range []float32{0, -20, -40, -60} {
			kind := pointer.Move
			if i == 0 {
				kind = pointer.Press
			}
			h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: at.Add(f32.Pt(0, delta)), Time: time.Second + time.Duration(i)*50*time.Millisecond})
			h.frame()
		}
		h.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: at.Add(f32.Pt(0, -60)), Time: 1200 * time.Millisecond})
		h.frame()
		h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, 10000)})
		h.frame()
		if h.control(t, "Settings header", semantic.Unknown) != header || h.control(t, "Settings actions", semantic.Unknown) != actions {
			t.Fatal("scrolling settings moved its title or actions")
		}
		h.click(t, "Save", semantic.Button)
		if a.settings != nil {
			t.Fatal("save became unreachable after scrolling")
		}
	}
}

func TestPhoneListScrollsByTouchWithoutMovingHeader(t *testing.T) {
	a := testApp(t)
	a.lib.section = "recent"
	for i := range 8 {
		if _, err := a.store.Put(connection.Profile{Name: fmt.Sprintf("Touch fixture %d", i), Host: "unused.invalid", LastUsed: time.Now().Add(time.Duration(-i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 700)}
	h.frame()
	header := h.control(t, "Connection header", semantic.Unknown)
	body := h.control(t, "Connection list", semantic.Unknown)
	start := f32.Pt(float32(body.Min.X+body.Dx()/2), float32(body.Max.Y-40))
	for i, delta := range []float32{0, -40, -100, -180, -260, -320} {
		kind := pointer.Move
		if i == 0 {
			kind = pointer.Press
		}
		h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 1, Position: start.Add(f32.Pt(0, delta)), Time: time.Second + time.Duration(i)*50*time.Millisecond})
		h.frame()
	}
	h.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: start.Add(f32.Pt(0, -320)), Time: 1400 * time.Millisecond})
	h.frame()
	if after := h.control(t, "Connection header", semantic.Unknown); after != header {
		t.Fatalf("touch scrolling moved the header: %v -> %v", header, after)
	}
	if card := h.control(t, "Connect to Touch fixture 2", semantic.Button); !card.Overlaps(body) {
		t.Fatalf("touch scrolling did not reveal the next cards: %v", card)
	}
	if a.prompt != nil || a.sess != nil {
		t.Fatal("swiping the list accidentally connected to a card")
	}
}

func TestPhoneSafeAreasAndSystemBarsFollowFullScreenPages(t *testing.T) {
	a := testApp(t)
	var barColor color.NRGBA
	a.systemBars = func(bg color.NRGBA) { barColor = bg }
	content := a.WindowContent()
	h := &appHarness{}
	frame := func() *image.RGBA {
		for range 3 {
			content.Layout(gioapp.NewContext(&h.ops, gioapp.FrameEvent{
				Now: time.Now(), Size: image.Pt(390, 700), Source: h.router.Source(),
				Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Insets: gioapp.Insets{Top: 24, Bottom: 20},
			}))
			h.router.Frame(&h.ops)
		}
		return snapshotHarness(t, h)
	}
	check := func(want color.NRGBA) {
		t.Helper()
		pixels := frame()
		if barColor != want {
			t.Fatalf("native system-bar background=%v want=%v", barColor, want)
		}
		for _, at := range []image.Point{{20, 0}, {370, 10}, {20, 699}, {370, 690}} {
			if got := color.NRGBAModel.Convert(pixels.At(at.X, at.Y)); got != want {
				t.Fatalf("safe area %v does not match page: got=%v want=%v", at, got, want)
			}
		}
	}
	check(colGround)
	a.openEditor(connection.Profile{})
	check(colEditor)
	a.editor = nil
	a.openSettings()
	check(colGround)
	a.settings = nil
	a.sess = &sessionView{a: a, screen: touchScreen(), connecting: true}
	check(black)
	a.sess = nil
	check(colGround)
}
