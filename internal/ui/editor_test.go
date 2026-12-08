package ui

import (
	"image"
	"image/color"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/gpu/headless"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"

	"github.com/dyike/mirage/internal/connection"
)

func snapshotHarness(t *testing.T, harness *appHarness) *image.RGBA {
	t.Helper()
	size := harness.size
	if size == (image.Point{}) {
		size = image.Pt(1194, 834)
	}
	window, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		t.Skipf("offscreen rendering unavailable: %v", err)
	}
	defer window.Release()
	if err := window.Frame(&harness.ops); err != nil {
		t.Fatal(err)
	}
	pixels := image.NewRGBA(image.Rectangle{Max: size})
	if err := window.Screenshot(pixels); err != nil {
		t.Fatal(err)
	}
	return pixels
}

func TestEditorCancelHasNoFocusOutline(t *testing.T) {
	a := testApp(t)
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	harness.click(t, "New Connection", semantic.Button)
	bounds := harness.control(t, "Cancel", semantic.Button)
	var resting color.Color
	for i := range 2 {
		pixels := snapshotHarness(t, harness)
		at := image.Pt(bounds.Min.X+1, bounds.Min.Y+bounds.Dy()/2)
		got := color.NRGBAModel.Convert(pixels.At(at.X, at.Y))
		if i == 0 {
			resting = got
		} else if got != resting {
			t.Fatalf("cancel has a focus outline: resting=%v focused=%v", resting, got)
		}
		harness.router.MoveFocus(key.FocusForward)
		harness.frame()
		harness.router.MoveFocus(key.FocusBackward)
		harness.frame()
	}
	harness.router.Queue(key.Event{Name: key.NameReturn, State: key.Press}, key.Event{Name: key.NameReturn, State: key.Release})
	harness.frame()
	if a.editor != nil {
		t.Fatal("hiding the focus outline disabled keyboard activation")
	}
}

func TestPasswordPromptPresentation(t *testing.T) {
	a := testApp(t)
	a.prompt = &prompt{a: a, c: connection.Profile{Name: "Studio Mac", Host: "studio.local", User: "tester", Proto: connection.ProtocolMac}}
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	harness.router.Queue(key.EditEvent{Text: "abcdefghij"})
	harness.frame()
	if a.prompt.password != "abcdefghij" {
		t.Fatal("password field lost input")
	}
	bounds := harness.control(t, "Password", semantic.Editor)
	if bounds.Dy() != 44 {
		t.Fatalf("password field height: %v", bounds)
	}
	pixels := snapshotHarness(t, harness)
	at := image.Pt(bounds.Min.X, bounds.Min.Y+bounds.Dy()/2)
	if got := color.NRGBAModel.Convert(pixels.At(at.X, at.Y)).(color.NRGBA); got == colGround ||
		got.R < colLine.R || got.R > colGround.R || got.G < colLine.G || got.G > colGround.G || got.B < colLine.B || got.B > colGround.B {
		t.Fatalf("password focus border is not neutral: %v", got)
	}
	ink := image.Rectangle{}
	for vertical := bounds.Min.Y + 10; vertical < bounds.Max.Y-10; vertical++ {
		for horizontal := bounds.Min.X + 10; horizontal < bounds.Max.X-10; horizontal++ {
			pixel := pixels.RGBAAt(horizontal, vertical)
			if pixel.R < 100 && pixel.G < 100 && pixel.B < 100 {
				ink = ink.Union(image.Rect(horizontal, vertical, horizontal+1, vertical+1))
			}
		}
	}
	if ink.Empty() || ink.Dx() > 110 {
		t.Fatalf("password dots are missing or too widely spaced: %v", ink)
	}
	dots := image.Rectangle{}
	for vertical := bounds.Min.Y + 4; vertical < bounds.Max.Y-4; vertical++ {
		for horizontal := bounds.Min.X + 20; horizontal < bounds.Min.X+80; horizontal++ {
			pixel := pixels.RGBAAt(horizontal, vertical)
			if pixel.R < 100 && pixel.G < 100 && pixel.B < 100 {
				dots = dots.Union(image.Rect(horizontal, vertical, horizontal+1, vertical+1))
			}
		}
	}
	if offset := dots.Min.Y + dots.Max.Y - bounds.Min.Y - bounds.Max.Y; dots.Empty() || offset < -2 || offset > 2 {
		t.Fatalf("password dots are not vertically centered: dots=%v field=%v", dots, bounds)
	}
	harness.router.MoveFocus(key.FocusForward)
	harness.frame()
	harness.router.Queue(key.Event{Name: key.NameReturn, State: key.Press}, key.Event{Name: key.NameReturn, State: key.Release})
	harness.frame()
	if a.prompt != nil || a.sess != nil {
		t.Fatal("keyboard cancel did not close the prompt without connecting")
	}
}

func TestPasswordSubmitUsesLatestEdit(t *testing.T) {
	for _, test := range []struct {
		name string
		edit string
		key  key.Name
	}{
		{name: "return", edit: "latest-edit", key: key.NameReturn},
		{name: "keypad enter", edit: "latest-edit", key: key.NameEnter},
		{name: "soft keyboard", edit: "latest-edit\n"},
		{name: "soft and hardware submit", edit: "latest-edit\n", key: key.NameReturn},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := testApp(t)
			// Invalid RDP identity keeps this password-submission test local,
			// including in preview builds where dialing is enabled.
			a.prompt = &prompt{a: a, c: connection.Profile{ID: "submit", Host: "unused.local", User: "\\", Proto: connection.ProtocolRDP, Remember: true}}
			harness := &appHarness{root: el.Root(a)}
			harness.frame()
			harness.router.Queue(key.EditEvent{Text: test.edit})
			if test.key != "" {
				harness.router.Queue(key.Event{Name: test.key, State: key.Press}, key.Event{Name: test.key, State: key.Release})
			}
			harness.frame()
			password, err := a.vault.Get("submit")
			if err != nil || password != "latest-edit" {
				t.Fatal("Enter submitted stale password instead of the latest editor value")
			}
			if a.prompt != nil {
				t.Fatal("submitting did not close the password prompt")
			}
		})
	}
}

func TestPasswordPromptRemembersOnlyWhenSelected(t *testing.T) {
	a := testApp(t)
	c, err := a.store.Put(connection.Profile{Host: "unused.local", Proto: connection.ProtocolMac})
	if err != nil {
		t.Fatal(err)
	}
	p := &prompt{a: a, c: c, password: "synthetic-secret", remember: kit.Switch("Remember password", false)}
	if err := p.savePassword(); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.vault.Get(c.ID); got != "" {
		t.Fatal("password saved without opting in")
	}
	p.remember.SetValue(true)
	if err := p.savePassword(); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.vault.Get(c.ID); got != p.password {
		t.Fatal("selected password not saved")
	}
	if got, ok := a.store.Get(c.ID); !ok || !got.Remember {
		t.Fatal("remember choice did not persist")
	}
	p.remember.SetValue(false)
	if err := p.savePassword(); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.vault.Get(c.ID); got != "" {
		t.Fatal("unselected password was retained")
	}
	if got, _ := a.store.Get(c.ID); got.Remember {
		t.Fatal("forget choice did not persist")
	}
}

func TestConnectionEditorIgnoresOutsidePress(t *testing.T) {
	for _, source := range []pointer.Source{pointer.Mouse, pointer.Touch} {
		t.Run(source.String(), func(t *testing.T) {
			a := testApp(t)
			h := &appHarness{root: el.Root(a)}
			h.frame()
			h.click(t, "New Connection", semantic.Button)
			draft := a.editor
			draft.c.Host = "server.example.com"
			draft.password = "unfinished password"
			h.frame()
			for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
				buttons := pointer.Buttons(0)
				if source == pointer.Mouse && kind == pointer.Press {
					buttons = pointer.ButtonPrimary
				}
				h.router.Queue(pointer.Event{Kind: kind, Source: source, PointerID: 1, Position: f32.Pt(10, 400), Buttons: buttons})
				h.frame()
			}
			if a.editor != draft || draft.c.Host != "server.example.com" || draft.password != "unfinished password" {
				t.Fatal("outside press closed the editor or discarded its draft")
			}
			h.click(t, "Cancel", semantic.Button)
			if a.editor != nil {
				t.Fatal("explicit Cancel no longer closes the editor")
			}
		})
	}
}
