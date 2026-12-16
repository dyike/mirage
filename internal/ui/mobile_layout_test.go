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
	// Phone widths use the scrolling card list; wider layouts show the
	// dashboard behind the overlay drawer instead.
	for _, size := range []image.Point{{320, 600}, {390, 700}} {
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
				// The header owns Add connection (+) and Library options (•••); the title
				// and header buttons stay pinned while the cards scroll beneath them.
				fixed := map[string]image.Rectangle{
					"Add connection":  h.control(t, "Add connection", semantic.Button),
					"Library options": h.control(t, "Library options", semantic.Button),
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
				h.click(t, "Library options", semantic.Button)
				if h.hasControl("New Connection", semantic.Button) {
					t.Fatal("duplicate New Connection row shown in library options menu")
				}
				for _, name := range []string{"Scan Nearby", "Settings"} {
					if bounds := h.control(t, name, semantic.Button); !bounds.In(image.Rectangle{Max: size.Mul(density)}) {
						t.Fatalf("%s menu row outside viewport: %v", name, bounds)
					}
				}
				h.click(t, "Library options", semantic.Button)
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
		closeBtn := h.control(t, "Close settings", semantic.Button)
		body := h.control(t, "Settings content", semantic.Unknown)
		if header.Overlaps(body) || closeBtn.Overlaps(body) || !closeBtn.In(image.Rectangle{Max: size}) {
			t.Fatalf("settings content overlaps fixed controls: header=%v body=%v close=%v", header, body, closeBtn)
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
		if h.control(t, "Settings header", semantic.Unknown) != header || h.control(t, "Close settings", semantic.Button) != closeBtn {
			t.Fatal("scrolling settings moved its title or close button")
		}
		h.click(t, "Close settings", semantic.Button)
		if a.settings != nil {
			t.Fatal("close became unreachable after scrolling")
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
	// The native system bar and the exposed safe bands must agree with the
	// page. Modal sheets dim the page once, so their bands keep one colour
	// while staying darker than the clean page.
	check := func(page color.NRGBA, dimmed bool) {
		t.Helper()
		pixels := frame()
		top, bottom := image.Pt(20, 0), image.Pt(20, 699)
		for _, pair := range [][2]image.Point{{{top.X, top.Y}, {370, 10}}, {{bottom.X, bottom.Y}, {370, 690}}} {
			if got, want := pixels.RGBAAt(pair[0].X, pair[0].Y), pixels.RGBAAt(pair[1].X, pair[1].Y); got != want {
				t.Fatalf("safe area %v disagrees with %v: got=%v want=%v", pair[0], pair[1], got, want)
			}
		}
		band := pixels.RGBAAt(top.X, top.Y)
		if dimmed {
			if barColor == page || int(band.R) >= int(page.R) {
				t.Fatalf("modal did not dim the page: bar=%v band=%v page=%v", barColor, band, page)
			}
			return
		}
		if barColor != page {
			t.Fatalf("native system-bar background=%v want=%v", barColor, page)
		}
		for _, at := range []image.Point{top, bottom} {
			if got := color.NRGBAModel.Convert(pixels.At(at.X, at.Y)); got != page {
				t.Fatalf("safe area %v does not match page: got=%v want=%v", at, got, page)
			}
		}
	}
	check(colEditor, false)
	a.openEditor(connection.Profile{})
	check(colEditor, true)
	a.editor = nil
	a.openSettings()
	check(colEditor, true)
	a.settings = nil
	a.sess = &sessionView{a: a, screen: touchScreen(), connecting: true}
	check(black, false)
	a.sess = nil
	check(colEditor, false)
}

func TestMobileSearchVisibleAboveKeyboardAndTapOutsideDismisses(t *testing.T) {
	a := testApp(t)
	a.safeTop, a.safeBottom = 54, 34
	var kbHidden int
	a.softwareKeyboard = func(show bool) {
		if !show {
			kbHidden++
		}
	}
	_, _ = a.store.Put(connection.Profile{Name: "Studio Mac", Host: "studio.local", Proto: connection.ProtocolMac})
	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844)}
	h.frame()

	// Tap search field, then simulate keyboard opening (viewport shrinks, safeBottom clears).
	h.click(t, "Search connections", semantic.Editor)
	h.size = image.Pt(390, 508)
	a.safeBottom = 0
	h.frame()

	searchBounds := h.control(t, "Search connections", semantic.Editor)
	if !searchBounds.In(image.Rectangle{Max: h.size}) || searchBounds.Dy() < 40 {
		t.Fatalf("search box clipped or hidden above keyboard: bounds=%v viewport=%v", searchBounds, h.size)
	}

	// Tapping empty space in the connection list outside the search box dismisses the keyboard.
	body := h.control(t, "Connection list", semantic.Unknown)
	empty := f32.Pt(float32(body.Min.X+body.Dx()/2), float32(searchBounds.Min.Y-40))
	h.router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: empty},
		pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: empty},
	)
	h.frame()
	if kbHidden == 0 {
		t.Fatal("tapping outside search field did not dismiss mobile keyboard")
	}
}
