//go:build (windows || linux) && !android

package ui

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/io/system"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/locale"
)

type desktopTestWindow struct {
	minimized, closed, maximized bool
	dragWidth                    float32
	dragX                        float32
}

func TestDesktopFrameMouseMotionTracksCanvas(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	h.root = s.a.WindowContent()
	w := &desktopTestWindow{}
	restore := core.SetCurrentWindow(w)
	defer restore()
	for _, density := range []float32{1, 1.25, 1.5, 2} {
		h.metric = unit.Metric{PxPerDp: density, PxPerSp: density}
		h.size = image.Pt(int(1194*density), int(834*density))
		h.frame()
		canvas := h.control(t, "Remote desktop canvas", semantic.Unknown)
		for _, step := range []float32{0.4, 0.5, 0.6, 0.7} {
			at := f32.Pt(float32(canvas.Min.X)+float32(canvas.Dx())*step, float32(canvas.Min.Y)+float32(canvas.Dy())/2)
			s.screen.input.(*recordedInput).q = nil
			h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: at})
			h.frame()
			q := s.screen.input.(*recordedInput).q
			local := at.Sub(f32.Pt(float32(canvas.Min.X), float32(canvas.Min.Y)))
			want := s.screen.remotePoint(local)
			if len(q) == 0 || q[len(q)-1].pos != want || !q[len(q)-1].move || s.screen.pointerAt != local {
				t.Fatalf("motion lost or translated incorrectly: dpi=%v screen=%v want=%v events=%+v pointer=%v local=%v", density, at, want, q, s.screen.pointerAt, local)
			}
		}
	}
}

func TestDesktopTitleDragUsesNativeHitTest(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	h.root = s.a.WindowContent()
	w := &desktopTestWindow{}
	restore := core.SetCurrentWindow(w)
	defer restore()
	for _, density := range []float32{1, 1.25, 1.5, 2} {
		h.metric = unit.Metric{PxPerDp: density, PxPerSp: density}
		h.size = image.Pt(int(1194*density), int(834*density))
		h.frame()
		var group image.Rectangle
		toolName := "Display"
		if s.a.unifiedNavigation() {
			toolName = "Session tools"
		} else {
			group = h.control(t, "Centered session controls", semantic.Unknown)
		}
		for _, x := range []float32{w.dragX + 10, w.dragX + w.dragWidth/2, w.dragX + w.dragWidth - 10} {
			if image.Pt(int(x*density), int(19*density)).In(group) {
				continue
			}
			if action, ok := h.router.ActionAt(f32.Pt(x*density, 19*density)); !ok || action != system.ActionMove {
				t.Errorf("title at x=%v density=%v is not a native move region: action=%v found=%v", x, density, action, ok)
			}
		}
		tool := h.control(t, toolName, semantic.Button)
		if action, ok := h.router.ActionAt(f32.Pt(float32(tool.Min.X+tool.Dx()/2), float32(tool.Min.Y+tool.Dy()/2))); ok && action == system.ActionMove {
			t.Fatal("centered tool became a native drag handle")
		}
		for _, at := range []f32.Point{f32.Pt(20, 19), f32.Pt(1170, 19), f32.Pt(700, 400)} {
			if action, ok := h.router.ActionAt(at.Mul(density)); ok && action == system.ActionMove {
				t.Errorf("window button or canvas became a move region: %v density=%v", at, density)
			}
		}
	}
}

func TestDesktopFrameRoutesRemoteAndLocalTyping(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	h.root = s.a.WindowContent()
	w := &desktopTestWindow{}
	restore := core.SetCurrentWindow(w)
	defer restore()
	h.frame()
	at := f32.Pt(700, 400)
	h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: at, Buttons: pointer.ButtonPrimary}, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at})
	h.frame()
	if !h.router.Source().Focused(s.screen) {
		t.Error("clicking the remote canvas did not retain keyboard focus")
	}
	s.screen.input.(*recordedInput).q = nil
	h.router.Queue(key.Event{Name: "A", State: key.Press}, key.Event{Name: "A", State: key.Release})
	h.frame()
	if len(s.screen.input.(*recordedInput).q) != 2 {
		t.Errorf("physical keys did not reach remote: %+v", s.screen.input.(*recordedInput).q)
	}
	open, closeTools := "Expand menu", "Collapse menu"
	if s.a.unifiedNavigation() {
		open, closeTools = "Session tools", "Session tools"
	}
	tapToolbarControl(t, h, closeTools)
	if h.router.Source().Focused(s.screen) {
		t.Error("collapsing the local session menu retained remote keyboard focus")
	}
	tapToolbarControl(t, h, open)
	s.screen.input.(*recordedInput).q = nil
	h.typeIn(t, "Search session connections", "test-host")
	if s.a.lib.query != "test-host" || len(s.screen.input.(*recordedInput).q) != 0 {
		t.Errorf("sidebar typing misrouted: query=%q remote=%+v", s.a.lib.query, s.screen.input.(*recordedInput).q)
	}
	// Real mouse events arrive in different frames, including after a local
	// editor owned the keyboard. Returning to the picture must restore input.
	for _, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
		buttons := pointer.Buttons(0)
		if kind == pointer.Press {
			buttons = pointer.ButtonPrimary
		}
		h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Mouse, Position: at, Buttons: buttons})
		h.frame()
	}
	if !h.router.Source().Focused(s.screen) {
		t.Error("returning from sidebar input lost remote focus")
	}
	s.screen.input.(*recordedInput).q = nil
	tapToolbarControl(t, h, "New Connection")
	h.typeIn(t, "Host", "test.example")
	if s.a.editor.c.Host != "test.example" || len(s.screen.input.(*recordedInput).q) != 0 {
		t.Error("local connection form did not retain its own input")
	}
}

func (*desktopTestWindow) Frameless() bool                       { return true }
func (*desktopTestWindow) Focused() bool                         { return true }
func (w *desktopTestWindow) TitleBarArea(x, _, width, _ float32) { w.dragX, w.dragWidth = x, width }
func (w *desktopTestWindow) Minimize()                           { w.minimized = true }
func (w *desktopTestWindow) ToggleMaximize()                     { w.maximized = !w.maximized }
func (w *desktopTestWindow) Maximized() bool                     { return w.maximized }
func (w *desktopTestWindow) Close()                              { w.closed = true }

func TestDesktopTitleControlsStayOutsideSessionAndDialogs(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.a.desktop = true
	h.root = s.a.WindowContent()
	w := &desktopTestWindow{}
	restore := core.SetCurrentWindow(w)
	defer restore()
	labels := locale.Current()
	h.frame()
	shot := snapshotHarness(t, h)
	if s.a.unifiedNavigation() && !s.a.lib.sidebarCollapsed() {
		if got := color.NRGBAModel.Convert(shot.At(2, 2)); got != colSidebar {
			t.Fatalf("expanded sidebar title area: got %v want %v", got, colSidebar)
		}
		if got := color.NRGBAModel.Convert(shot.At(int(sessionSidebarWidth)-1, 2)); got != s.a.navigationColors().divider {
			t.Fatalf("sidebar titlebar vertical divider did not reach top: got %v want %v", got, s.a.navigationColors().divider)
		}
		if got := color.NRGBAModel.Convert(shot.At(int(sessionSidebarWidth)+2, 2)); got != s.a.navigationColors().bar {
			t.Fatalf("session title bar lost its theme: got %v want %v", got, s.a.navigationColors().bar)
		}
	} else if got := color.NRGBAModel.Convert(shot.At(2, 2)); got != s.a.navigationColors().bar {
		t.Fatalf("session title bar lost its theme: got %v want %v", got, s.a.navigationColors().bar)
	}
	if dir := os.Getenv("MIRAGE_DESKTOP_PREVIEW"); dir != "" {
		file, err := os.Create(filepath.Join(dir, "desktop-window-controls.png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(file, shot)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, size := range []image.Point{{1194, 834}, {480, 360}} {
		h.size = size
		h.frame()
		canvas := h.control(t, "Remote desktop canvas", semantic.Unknown)
		for _, label := range []string{labels.Minimize, labels.Maximize, labels.Close} {
			button := h.control(t, label, semantic.Button)
			if !button.In(image.Rectangle{Max: size}) || button.Overlaps(canvas) || button.Max.Y > 39 {
				t.Fatalf("window button overlaps content: %s %v", label, button)
			}
		}
	}
	if w.dragWidth <= 0 || s.a.viewPx.Y != h.size.Y-39 {
		t.Fatalf("title bar did not reserve its own area: drag=%v viewport=%v", w.dragWidth, s.a.viewPx)
	}
	menu := "Collapse menu"
	if s.a.unifiedNavigation() {
		menu = "Session tools"
	}
	for _, name := range []string{"Hide connections", menu} {
		bounds := h.control(t, name, semantic.Button)
		_, draggable := h.router.ActionAt(f32.Pt(float32(bounds.Min.X+bounds.Dx()/2), float32(bounds.Min.Y+bounds.Dy()/2)))
		if bounds.Max.Y > 38 || draggable {
			t.Fatalf("navigation toggle is outside title bar or inside drag region: %s %v drag=%v", name, bounds, w.dragX)
		}
	}
	canvas := s.screen.viewSize
	tapToolbarControl(t, h, "Hide connections")
	if !s.a.unifiedNavigation() {
		tapToolbarControl(t, h, "Collapse menu")
	}
	if !s.a.unifiedNavigation() && (!s.hideBar || hasSessionControl(h, "Session connections sidebar") || s.screen.viewSize.Y < canvas.Y) {
		t.Fatal("title toggles did not collapse navigation or shrank the canvas")
	}
	h.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(float32(h.size.X/2), 2)})
	h.frame()
	tapToolbarControl(t, h, "Show connections")
	if !s.a.unifiedNavigation() {
		tapToolbarControl(t, h, "Expand menu")
	}
	tapToolbarControl(t, h, labels.Minimize)
	tapToolbarControl(t, h, labels.Maximize)
	if !w.minimized || !w.maximized {
		t.Fatal("window controls did not invoke the native actions")
	}
	tapToolbarControl(t, h, labels.Restore)
	if w.maximized {
		t.Fatal("restore did not leave maximized mode")
	}
	s.a.openSettings()
	h.frame()
	tapToolbarControl(t, h, labels.Close)
	if !w.closed || len(s.screen.input.(*recordedInput).q) != 0 {
		t.Fatal("dialog blocked title controls or sent remote input")
	}
}
