package ui

import (
	"image"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/vt"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/mirage/internal/session"
)

type terminalModel struct {
	engine *session.Terminal
	text   []string
	keys   []uv.KeyPressEvent
	mouse  []uv.MouseEvent
}

func newTerminalModel(t *testing.T) *terminalModel {
	t.Helper()
	em := vt.NewEmulator(40, 10)
	t.Cleanup(func() { em.Close() })
	return &terminalModel{engine: &session.Terminal{Emulator: em}}
}
func (m *terminalModel) Text(value string, _ bool) bool { m.text = append(m.text, value); return true }
func (m *terminalModel) Key(k uv.KeyPressEvent) bool    { m.keys = append(m.keys, k); return true }
func (m *terminalModel) Mouse(v uv.MouseEvent) bool     { m.mouse = append(m.mouse, v); return true }
func (m *terminalModel) Resize(w, h int) bool           { m.engine.Emulator.Resize(w, h); return true }
func (m *terminalModel) SyncScreen(s, w, h int, f *session.TerminalFrame) bool {
	return m.engine.SyncScreen(s, w, h, f)
}

func TestTerminalIMECompositionAndGeometry(t *testing.T) {
	for _, scale := range []float32{1, 2} {
		model := newTerminalModel(t)
		term := &terminalView{session: &sessionView{}, terminal: model}
		h := &appHarness{size: image.Pt(int(400*scale), int(240*scale)), metric: unit.Metric{PxPerDp: scale, PxPerSp: scale}}
		h.root = core.Func(func(g core.C) core.D { d := term.Layout(g); g.Execute(key.FocusCmd{Tag: term}); return d })
		h.frame()
		h.router.Queue(key.EditEvent{Text: "ni"}, key.CompositionEvent{Start: 0, End: 2}, key.SelectionEvent{Start: 2, End: 2})
		h.frame()
		if len(model.text) != 0 {
			t.Fatal("preedit sent to SSH")
		}
		state := h.router.EditorState()
		if state.Snippet.Text != "ni" || state.Selection.CompositionBounds.Empty() || state.Selection.Caret.Ascent <= 0 {
			t.Fatalf("IME state missing: %+v", state)
		}
		h.router.Queue(key.Event{Name: key.NameSpace, State: key.Press}, key.EditEvent{Text: "你好", Range: key.Range{Start: 0, End: 2}}, key.CompositionEvent{Start: 0, End: 2})
		h.frame()
		if len(model.text) != 0 || len(model.keys) != 0 {
			t.Fatal("candidate key escaped composition")
		}
		h.router.Queue(key.CompositionEvent{Start: -1, End: -1})
		h.frame()
		if strings.Join(model.text, "") != "你好" {
			t.Fatalf("commit: %q", model.text)
		}
		if h.router.EditorState().Snippet.Text != "" {
			t.Fatal("committed text retained locally")
		}
		h.router.Queue(key.EditEvent{Text: "cancel"}, key.CompositionEvent{Start: 0, End: 6})
		h.frame()
		h.router.Queue(key.EditEvent{Text: "", Range: key.Range{Start: 0, End: 6}}, key.CompositionEvent{Start: -1, End: -1})
		h.frame()
		if strings.Join(model.text, "") != "你好" {
			t.Fatal("cancel sent preedit")
		}
		// An empty composing range must not leave composing stuck on.
		h.router.Queue(key.CompositionEvent{Start: 0, End: 0})
		h.frame()
		if term.ime.composing {
			t.Fatal("empty composition range kept composing active")
		}
	}
}

func TestTerminalNativePreeditDisplayAndCommit(t *testing.T) {
	a := &App{}
	model := newTerminalModel(t)
	s := &sessionView{a: a}
	term := &terminalView{session: s, terminal: model, scroll: 2}
	s.terminalView = term
	a.sess = s
	h := &appHarness{size: image.Pt(400, 240), metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	h.root = core.Func(func(g core.C) core.D { d := term.Layout(g); g.Execute(key.FocusCmd{Tag: term}); return d })
	h.frame()
	h.frame() // receive focus

	a.SetNativeComposition("ni'hao", 6, true)
	if term.scroll != 0 {
		t.Fatalf("native preedit did not snap scroll to bottom: %d", term.scroll)
	}
	h.frame()
	if len(model.text) != 0 {
		t.Fatalf("native preedit leaked to SSH: %+v", model.text)
	}
	if preedit, caret, ok := term.activePreedit(); !ok || string(preedit) != "ni'hao" || caret != 6 {
		t.Fatalf("activePreedit = (%q, %d, %v)", string(preedit), caret, ok)
	}
	if h.router.EditorState().Selection.CompositionBounds.Empty() {
		t.Fatal("native preedit did not paint composition bounds")
	}

	// Clearing preedit and committing Chinese sends only the committed text.
	a.SetNativeComposition("", 0, false)
	h.router.Queue(key.EditEvent{Text: "你好"})
	h.frame()
	if strings.Join(model.text, "") != "你好" {
		t.Fatalf("committed text = %q, want %q", strings.Join(model.text, ""), "你好")
	}
	if _, _, ok := term.activePreedit(); ok {
		t.Fatal("cleared native preedit remained active")
	}
	if !h.router.EditorState().Selection.CompositionBounds.Empty() {
		t.Fatal("cleared native preedit kept composition bounds")
	}
}
func TestTerminalFractionalScrollAndSelection(t *testing.T) {
	model := newTerminalModel(t)
	term := &terminalView{session: &sessionView{}, terminal: model}
	h := &appHarness{root: term, size: image.Pt(400, 240)}
	h.frame()
	for range 4 {
		term.handleTerminalPointer(core.C{}, pointer.Event{Kind: pointer.Scroll, Scroll: f32.Pt(0, -5)}, 8, 20)
	}
	if term.scroll != 1 || term.scrollRemainder != 0 {
		t.Fatalf("fractional scroll lost: %d %f", term.scroll, term.scrollRemainder)
	}
	cells := []uv.Cell{{Content: "中", Width: 2}, {}, {Content: "文", Width: 2}, {}, {Content: " ", Width: 1}, {Content: "x", Width: 1}}
	if got := terminalSelectionText(cells, 6, 1, 4); got != "中文" {
		t.Fatalf("split wide glyph: %q", got)
	}
}
func TestTerminalRowCacheInvalidatesOnlyChangedRow(t *testing.T) {
	model := newTerminalModel(t)
	term := &terminalView{session: &sessionView{}, terminal: model}
	h := &appHarness{root: term, size: image.Pt(400, 240)}
	h.frame()
	first, second := term.rowPaints[0].key, term.rowPaints[1].key
	h.frame()
	if term.rowPaints[0].key != first || term.rowPaints[1].key != second {
		t.Fatal("idle frame invalidated cache")
	}
	model.engine.Write([]byte("updated"))
	h.frame()
	if term.rowPaints[0].key == first || term.rowPaints[1].key != second {
		t.Fatal("dirty row cache invalidation incorrect")
	}
}

func TestTerminalIMEKeepsCommitOnBackpressure(t *testing.T) {
	i := terminalIME{}
	i.edit(key.EditEvent{Text: "你好"})
	i.flush(func(string) bool { return false })
	if string(i.text) != "你好" {
		t.Fatal("busy input dropped commit")
	}
	var sent string
	i.flush(func(s string) bool { sent = s; return true })
	if sent != "你好" || len(i.text) != 0 {
		t.Fatal("commit retry failed")
	}
}
func TestTerminalMouseShiftSelectionAndRelease(t *testing.T) {
	model := newTerminalModel(t)
	term := &terminalView{session: &sessionView{}, terminal: model, frame: session.TerminalFrame{Columns: 40, Rows: 10, Mouse: true}}
	h := &appHarness{root: term}
	h.frame()
	// Set mouse mode on the snapshot to exercise native event conversion.
	term.frame.Mouse = true
	g := core.C{Ops: &h.ops, Source: h.router.Source()}
	term.handleTerminalPointer(g, pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(16, 60)}, 8, 20)
	term.handleTerminalPointer(g, pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(16, 60)}, 8, 20)
	if len(model.mouse) != 2 {
		t.Fatal("mouse events not forwarded")
	}
	release := model.mouse[1].(uv.MouseReleaseEvent)
	if release.Button != uv.MouseRight || release.X != 2 || release.Y != 3 {
		t.Fatalf("release lost button: %+v", release)
	}
	term.handleTerminalPointer(g, pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Modifiers: key.ModShift, Position: f32.Pt(0, 0)}, 8, 20)
	term.handleTerminalPointer(g, pointer.Event{Kind: pointer.Drag, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Modifiers: key.ModShift, Position: f32.Pt(24, 0)}, 8, 20)
	if !term.selected || len(model.mouse) != 2 {
		t.Fatal("Shift did not select locally")
	}
}

func TestTerminalTouchScrollsHistory(t *testing.T) {
	model := newTerminalModel(t)
	term := &terminalView{session: &sessionView{}, terminal: model}
	h := &appHarness{root: term, size: image.Pt(400, 240)}
	h.frame()
	model.engine.Write([]byte(strings.Repeat("history line\r\n", 100)))
	h.frame()
	for _, e := range []pointer.Event{
		{Kind: pointer.Press, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(100, 50)},
		{Kind: pointer.Move, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(100, 170)},
		{Kind: pointer.Release, Source: pointer.Touch, PointerID: 1, Position: f32.Pt(100, 170)},
	} {
		h.router.Queue(e)
		h.frame()
	}
	if term.scroll == 0 || term.touchScrolling {
		t.Fatalf("touch history scroll=%d active=%v", term.scroll, term.touchScrolling)
	}
}
