package ui

import (
	"image"
	"testing"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/layout"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

type appHarness struct {
	root       core.Widget
	router     input.Router
	ops        op.Ops
	size       image.Point
	metric     unit.Metric
	afterFrame func()
}

func (harness *appHarness) frame() {
	harness.frameAt(time.Now())
}

func (harness *appHarness) frameAt(now time.Time) {
	size := harness.size
	if size == (image.Point{}) {
		size = image.Pt(1194, 834)
	}
	metric := harness.metric
	if metric == (unit.Metric{}) {
		metric = unit.Metric{PxPerDp: 1, PxPerSp: 1}
	}
	for range 3 {
		harness.ops.Reset()
		harness.root.Layout(layout.Context{Ops: &harness.ops, Source: harness.router.Source(), Now: now, Constraints: layout.Exact(size), Metric: metric})
		harness.router.Frame(&harness.ops)
		if harness.afterFrame != nil {
			harness.afterFrame()
		}
	}
}

func (harness *appHarness) control(t *testing.T, name string, class semantic.ClassOp) image.Rectangle {
	t.Helper()
	var found image.Rectangle
	var visit func(input.SemanticNode)
	visit = func(node input.SemanticNode) {
		if node.Desc.Description == "el-inert" {
			return
		}
		if node.Desc.Label == name && node.Desc.Class == class {
			found = node.Desc.Bounds
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	for _, node := range harness.router.AppendSemantics(nil) {
		visit(node)
	}
	if found.Empty() {
		t.Fatalf("missing control %q", name)
	}
	return found
}

func revealControl(t *testing.T, h *appHarness, container, name string, class semantic.ClassOp) image.Rectangle {
	t.Helper()
	for attempt := 0; attempt < 60; attempt++ {
		body := h.control(t, container, semantic.Unknown)
		var match image.Rectangle
		var visit func(input.SemanticNode)
		visit = func(n input.SemanticNode) {
			if n.Desc.Description == "el-inert" {
				return
			}
			if n.Desc.Label == name && n.Desc.Class == class && !n.Desc.Bounds.Empty() && n.Desc.Bounds.In(body) {
				match = n.Desc.Bounds
			}
			for _, child := range n.Children {
				visit(child)
			}
		}
		for _, root := range h.router.AppendSemantics(nil) {
			visit(root)
		}
		if !match.Empty() {
			return match
		}
		delta := min(float32(80)*max(1, h.metric.PxPerDp), max(3, float32(body.Dy())*.12))
		if attempt == 0 {
			delta = -10000
		}
		h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse,
			Position: f32.Pt(float32(body.Max.X-8), float32(body.Min.Y+body.Dy()/2)), Scroll: f32.Pt(0, delta)})
		h.frame()
	}
	t.Fatalf("could not reveal %q in %q %v", name, container, h.control(t, container, semantic.Unknown))
	return image.Rectangle{}
}

func (harness *appHarness) click(t *testing.T, name string, class semantic.ClassOp) {
	t.Helper()
	if prepareDockCategory(t, harness, name) {
		return
	}
	bounds := harness.control(t, name, class)
	position := f32.Pt(float32(bounds.Min.X+bounds.Dx()/2), float32(bounds.Min.Y+bounds.Dy()/2))
	harness.router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: position}, pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: position}, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: position})
	harness.frame()
	harness.settleSidebar(name)
}

func (harness *appHarness) settleSidebar(name string) {
	switch name {
	case "Hide sidebar", "Show sidebar", "Hide connections", "Show connections":
		harness.frameAt(time.Now().Add(sidebarMotionDuration + time.Millisecond))
	}
}

// hasControl reports whether a semantic control with this label exists.
func (harness *appHarness) hasControl(name string, class semantic.ClassOp) bool {
	var found bool
	var visit func(input.SemanticNode)
	visit = func(node input.SemanticNode) {
		if node.Desc.Description == "el-inert" {
			return
		}
		if node.Desc.Label == name && node.Desc.Class == class {
			found = true
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	for _, node := range harness.router.AppendSemantics(nil) {
		visit(node)
	}
	return found
}

// openLibraryMenu reveals the library's ••• options, which now own New
// Connection and Settings.
func (harness *appHarness) openLibraryMenu(t *testing.T) {
	t.Helper()
	if harness.hasControl("New Connection", semantic.Button) || harness.hasControl("Settings", semantic.Button) {
		return
	}
	harness.click(t, "Library options", semantic.Button)
}

// newConnection opens the connection editor from the library.
func (harness *appHarness) newConnection(t *testing.T) {
	t.Helper()
	harness.openLibraryMenu(t)
	harness.click(t, "New Connection", semantic.Button)
}

// openLibrarySettings opens Settings from the library.
func (harness *appHarness) openLibrarySettings(t *testing.T) {
	t.Helper()
	harness.openLibraryMenu(t)
	harness.click(t, "Settings", semantic.Button)
}

// closeLibraryDrawer collapses the iPad overlay drawer so the dashboard
// beneath its scrim accepts clicks.
func (harness *appHarness) closeLibraryDrawer(t *testing.T) {
	t.Helper()
	if !harness.hasControl("Dismiss sidebar", semantic.Button) {
		return
	}
	harness.click(t, "Hide sidebar", semantic.Button)
	harness.frameAt(time.Now().Add(sidebarMotionDuration + time.Millisecond))
}

// scrollBodyBy scrolls the named scrollable region by dy dp.
func (harness *appHarness) scrollBodyBy(t *testing.T, bodyName string, dy float32) {
	t.Helper()
	body := harness.control(t, bodyName, semantic.Unknown)
	at := f32.Pt(float32(body.Min.X+20), float32(body.Min.Y+20))
	harness.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, dy)})
	harness.frame()
}

// revealControl scrolls the named body until the labelled control becomes
// reachable; long forms push later groups below the fold.
func (harness *appHarness) revealControl(t *testing.T, bodyName, name string, class semantic.ClassOp) {
	t.Helper()
	for range 20 {
		if harness.hasControl(name, class) {
			return
		}
		harness.scrollBodyBy(t, bodyName, 120)
	}
	t.Fatalf("missing control %q after scrolling %s", name, bodyName)
}

func (harness *appHarness) typeIn(t *testing.T, name, text string) {
	t.Helper()
	harness.click(t, name, semantic.Editor)
	harness.router.Queue(key.EditEvent{Range: harness.router.EditorState().Selection.Range, Text: text})
	harness.frame()
}

func TestConnectionLibraryJourney(t *testing.T) {
	a := testApp(t)
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	harness.closeLibraryDrawer(t)
	harness.newConnection(t)
	if a.editor == nil {
		t.Fatal("new connection did not open editor")
	}
	bounds := harness.control(t, "Save & Connect", semantic.Button)
	if bounds.Max.Y > 834 || bounds.Min.Y < 0 {
		t.Fatalf("save button outside viewport: %v", bounds)
	}
	harness.click(t, "Save", semantic.Button)
	if a.editor == nil || a.editor.err == "" {
		t.Fatal("empty form did not show validation error")
	}
	harness.typeIn(t, "Name", "书房 Mac")
	harness.typeIn(t, "Host", "studio.local")
	harness.typeIn(t, "Username", "tester")
	harness.click(t, "Save", semantic.Button)
	if a.editor != nil || len(a.store.List()) != 1 {
		t.Fatal("saving did not return to library")
	}
	harness.click(t, "Options for 书房 Mac", semantic.Button)
	if a.prompt != nil {
		t.Fatal("menu button also triggered connection")
	}
	harness.click(t, "Add to Favorites", semantic.Button)
	if !a.store.List()[0].Favorite {
		t.Fatal("favorite action did not save")
	}
	harness.click(t, "Options for 书房 Mac", semantic.Button)
	harness.click(t, "Delete", semantic.Button)
	if a.deleting == nil || len(a.store.List()) != 1 {
		t.Fatal("delete did not ask for confirmation")
	}
	harness.click(t, "Cancel", semantic.Button)
	if a.deleting != nil || len(a.store.List()) != 1 {
		t.Fatal("cancel removed connection")
	}
}

func TestSessionKeyboardPreservesRemoteFocus(t *testing.T) {
	a := testApp(t)
	screen := touchScreen()
	a.sess = &sessionView{a: a, conn: connection.Profile{Name: "Mac", Proto: connection.ProtocolMac, Quality: connection.QualityAuto}, screen: screen, size: image.Pt(1024, 768), rateAt: time.Now()}
	harness := &appHarness{root: el.Root(a)}
	harness.frame()
	harness.click(t, "Keyboard", semantic.Button)
	if !screen.keyboard || !harness.router.Source().Focused(screen) {
		t.Fatal("keyboard button did not focus the remote screen")
	}
	harness.click(t, "⌘", semantic.Button)
	if !screen.latched(rfb.XKSuperL) || !harness.router.Source().Focused(screen) {
		t.Fatalf("modifier lost focus or released immediately: latched=%v focused=%v events=%+v", screen.latched(rfb.XKSuperL), harness.router.Source().Focused(screen), screen.input.(*recordedInput).q)
	}
	harness.click(t, "Function keys", semantic.Button)
	harness.click(t, "F1", semantic.Button)
	if screen.latched(rfb.XKSuperL) {
		t.Fatal("function key did not consume modifier")
	}
	var pressed bool
	for _, event := range screen.input.(*recordedInput).q {
		if event.isKey && event.sym == rfb.XKF1 && event.down {
			pressed = true
		}
	}
	if !pressed {
		t.Fatal("F1 was not sent")
	}
	harness.click(t, "Hide keyboard", semantic.Button)
	if screen.keyboard {
		t.Fatal("keyboard did not close")
	}
}
