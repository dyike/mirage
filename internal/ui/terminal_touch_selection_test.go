package ui

import (
	"image"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/mirage/internal/connection"
)

func TestTerminalTouchSelectAdjustAndScroll(t *testing.T) {
	model := newTerminalModel(t)
	model.engine.Write([]byte("hello 中文 world"))
	term := &terminalView{session: &sessionView{}, terminal: model}
	model.SyncScreen(0, 40, 10, &term.frame)
	var ops op.Ops
	g := core.C{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	send := func(kind pointer.Kind, x, y float32) {
		term.handleTerminalPointer(g, pointer.Event{Source: pointer.Touch, Kind: kind, Position: f32.Pt(x, y), PointerID: 1}, 10, 20)
	}
	send(pointer.Press, 25, 10)
	g.Now = g.Now.Add(terminalLongPress)
	term.updateTouchSelection(g, 10, 20)
	if !term.selected || term.anchor != 0 || term.caret != 4 {
		t.Fatalf("long press: %d..%d selected=%v", term.anchor, term.caret, term.selected)
	}
	send(pointer.Release, 25, 10)
	send(pointer.Press, 50, 20)
	send(pointer.Drag, 95, 20)
	send(pointer.Release, 95, 20)
	if got := terminalSelectionText(term.frame.Cells, 40, term.anchor, term.caret); got != "hello 中文" {
		t.Fatalf("adjusted selection: %q", got)
	}
	// A tap outside dismisses selection; moving before the deadline scrolls.
	send(pointer.Press, 200, 100)
	send(pointer.Drag, 200, 140)
	g.Now = g.Now.Add(time.Second)
	send(pointer.Release, 200, 140)
	if term.selected || term.scroll == 0 {
		t.Fatalf("swipe became selection or did not scroll: selected=%v scroll=%d", term.selected, term.scroll)
	}
	// Long press on either half of a wide glyph copies the whole character.
	send(pointer.Press, 75, 10)
	g.Now = g.Now.Add(terminalLongPress)
	term.updateTouchSelection(g, 10, 20)
	send(pointer.Release, 75, 10)
	if got := terminalSelectionText(term.frame.Cells, 40, term.anchor, term.caret); got != "中" {
		t.Fatalf("wide selection: %q", got)
	}
}

func TestTerminalSelectionToolbarCopiesWithoutResizing(t *testing.T) {
	a := testApp(t)
	model := newTerminalModel(t)
	s := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolSSH, Host: "example.com"}, screen: newScreen(), terminal: model.engine}
	term := &terminalView{session: s, terminal: model}
	s.terminalView = term
	a.sess = s
	h := &appHarness{root: a.WindowContent(), size: image.Pt(390, 700)}
	h.frame()
	model.engine.Write([]byte("hello 中文"))
	h.frame()
	rows := term.rows
	term.anchor, term.caret, term.selected = 0, 9, true
	h.frame()
	menu := h.control(t, "Terminal selection actions", semantic.Unknown)
	copyButton := h.control(t, "Copy", semantic.Button)
	pasteButton := h.control(t, "Paste", semantic.Button)
	selectAll := h.control(t, "Select all", semantic.Button)
	if menu.Dx() > 280 || pasteButton.Min.X-copyButton.Max.X > 2 || selectAll.Min.X-pasteButton.Max.X > 2 {
		t.Fatalf("selection menu is spread out: %v", menu)
	}
	if menu.Max.Y >= h.control(t, "Escape", semantic.Button).Min.Y {
		t.Fatal("selection menu remained in bottom dock")
	}
	h.click(t, "Copy", semantic.Button)
	mime, data, ok := h.router.WriteClipboard()
	if !ok || mime != "application/text" || string(data) != "hello 中文" {
		t.Fatalf("clipboard: %s %q %v", mime, data, ok)
	}
	if term.rows != rows {
		t.Fatal("selection toolbar resized terminal")
	}
	if term.selected {
		t.Fatal("copy did not dismiss selection")
	}
	term.anchor, term.caret, term.selected = 0, 9, true
	h.frame()
	h.click(t, "Cancel selection", semantic.Button)
	if term.selected {
		t.Fatal("cancel kept selection")
	}
	h.control(t, "Escape", semantic.Button)
}

func TestTerminalSelectionMenuStaysBesideVisibleHandle(t *testing.T) {
	a := testApp(t)
	a.safeTop, a.safeBottom = 32, 20
	model := newTerminalModel(t)
	s := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolSSH}, screen: newScreen(), terminal: model.engine}
	term := &terminalView{session: s, terminal: model}
	s.terminalView, a.sess = term, s
	h := &appHarness{root: a.WindowContent(), size: image.Pt(834, 1210)}
	h.frame()
	gridTop := int(a.safeTop) + 10
	term.selectAll()
	h.frame()
	menu := h.control(t, "Terminal selection actions", semantic.Unknown)
	if menu.Min.Y != gridTop+term.cellH+8 {
		t.Fatalf("first row selection at %d, menu %v", gridTop, menu)
	}

	// Moving the trailing handle to the right edge keeps every action inside
	// the grid and places the menu above that row in the same coordinate space.
	row := term.frame.Rows / 2
	term.caret = (row+1)*term.frame.Columns - 1
	term.menuAtEnd = true
	h.frame()
	menu = h.control(t, "Terminal selection actions", semantic.Unknown)
	if menu.Max.X > h.size.X-14 || menu.Max.Y != gridTop+row*term.cellH-8 {
		t.Fatalf("trailing handle on row %d, menu %v", row, menu)
	}
	term.caret = len(term.frame.Cells) - 1
	s.showExtra = true
	h.frame()
	menu = h.control(t, "Terminal selection actions", semantic.Unknown)
	dock := h.control(t, "Keyboard extensions", semantic.Unknown)
	if menu.Max.Y > dock.Min.Y {
		t.Fatalf("floating key rows cover selection menu: %v above %v", menu, dock)
	}
}

func TestTerminalSelectionSurvivesLiveRefresh(t *testing.T) {
	a := testApp(t)
	model := newTerminalModel(t)
	s := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolSSH, Host: "example.com"}, screen: newScreen(), terminal: model.engine}
	term := &terminalView{session: s, terminal: model}
	s.terminalView = term
	a.sess = s
	h := &appHarness{root: a.WindowContent(), size: image.Pt(390, 700)}
	h.frame()
	model.engine.Write([]byte("hello 中文"))
	h.frame()

	term.anchor, term.caret, term.selected = 0, 9, true
	h.frame()

	// Simulate live streaming output (spinners, logs, code agent tokens) while selecting.
	model.engine.Write([]byte("\r\nstreaming token 1\r\nstreaming token 2"))
	h.frame()
	h.frame()
	if !term.selected {
		t.Fatal("live terminal refresh cleared active selection")
	}

	h.click(t, "Copy", semantic.Button)
	mime, data, ok := h.router.WriteClipboard()
	if !ok || mime != "application/text" || string(data) != "hello 中文" {
		t.Fatalf("copied shifted text instead of frozen selection: %s %q %v", mime, data, ok)
	}
	if term.selected {
		t.Fatal("copy did not dismiss selection")
	}
	// After dismissal, the live output resumes immediately on the next frame.
	h.frame()
	if !strings.Contains(term.semanticText, "streaming token 2") {
		t.Fatalf("live output did not resume after copy: %q", term.semanticText)
	}
}

func TestTerminalTouchReportsClicksToTUI(t *testing.T) {
	for _, gesture := range []string{"tap", "swipe", "long press", "cancel", "history", "no mouse"} {
		t.Run(gesture, func(t *testing.T) {
			model := newTerminalModel(t)
			model.engine.Write([]byte("hello"))
			term := &terminalView{session: &sessionView{}, terminal: model}
			model.SyncScreen(0, 40, 10, &term.frame)
			term.frame.Mouse = gesture != "no mouse"
			if gesture == "history" {
				term.scroll = 2
			}
			var ops op.Ops
			g := core.C{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
			send := func(kind pointer.Kind, y float32) {
				term.handleTerminalPointer(g, pointer.Event{Source: pointer.Touch, Kind: kind, Position: f32.Pt(25, y), PointerID: 1}, 10, 20)
			}
			send(pointer.Press, 30)
			if len(model.mouse) != 0 {
				t.Fatal("press sent before gesture was resolved")
			}
			release := pointer.Release
			y := float32(30)
			switch gesture {
			case "swipe":
				y = 70
				send(pointer.Drag, y)
			case "long press":
				g.Now = g.Now.Add(terminalLongPress)
			case "cancel":
				release = pointer.Cancel
			}
			send(release, y)
			var clicks, releases int
			for _, event := range model.mouse {
				switch m := event.(type) {
				case uv.MouseClickEvent:
					clicks++
					if m.X != 2 || m.Y != 1 || m.Button != uv.MouseLeft {
						t.Fatalf("wrong click: %+v", m)
					}
				case uv.MouseReleaseEvent:
					releases++
				}
			}
			want := 0
			if gesture == "tap" {
				want = 1
			}
			if clicks != want || releases != want {
				t.Fatalf("clicks=%d releases=%d, want %d", clicks, releases, want)
			}
		})
	}
}

func TestTerminalClipboardJoinsSoftWrapsOnly(t *testing.T) {
	for _, tc := range []struct {
		data, want   string
		rows, scroll int
	}{
		{"12345678more\r\nnext", "12345678more\nnext", 3, 0},
		{"12345678\r\nnext", "12345678\nnext", 2, 0},
		{"a space here", "a space here", 2, 0},
		{"12345678中文", "12345678中文", 2, 0},
		{"12345678more\r\nnext", "12345678more", 2, 1},
		{"old\r\n123456789", "123456789", 2, 0},
		{"head\r\n\r\ntail", "head\n\ntail", 3, 0},
	} {
		m := newTerminalModel(t)
		m.Resize(8, tc.rows)
		for _, r := range tc.data {
			m.engine.Write([]byte(string(r)))
		}
		v := &terminalView{session: &sessionView{}, terminal: m}
		m.SyncScreen(tc.scroll, 8, tc.rows, &v.frame)
		got := terminalSelectionLines(v.frame.Cells, 8, 0, len(v.frame.Cells)-1, v.frame.Continued)
		if got != tc.want {
			t.Errorf("%q: got %q want %q (continued %v)", tc.data, got, tc.want, v.frame.Continued)
			continue
		}
		v.acceptPaste([]byte(got))
		if len(m.text) != 1 || m.text[0] != tc.want {
			t.Fatalf("paste: %q", m.text)
		}
	}
}

func TestLongPressBlankSpacePlacesPasteAtLiveCursor(t *testing.T) {
	a := testApp(t)
	s, m, _ := sshTabModel(t, a, "Shell", "host")
	h := &appHarness{root: a.WindowContent(), size: image.Pt(834, 640)}
	h.frame()
	m.engine.Write([]byte("\033[999;21H"))
	h.frame()
	term := s.terminalView
	grid := h.control(t, "Terminal grid", semantic.Unknown)
	now := time.Now()
	term.touchOrigin = f32.Pt(1, float32(term.cellH*2))
	term.touchPending = true
	term.touchDeadline = now
	var ops op.Ops
	g := core.C{Ops: &ops, Now: now, Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	term.updateTouchSelection(g, term.cellW, term.cellH)
	term.handleTerminalTouch(g, pointer.Event{Kind: pointer.Drag, Source: pointer.Touch, Position: term.touchOrigin.Add(f32.Pt(1, 2))}, term.cellW, term.cellH)
	if !term.menuAtCursor {
		t.Fatal("tiny touch movement turned paste into selection")
	}
	h.frame()
	assertAtCursor := func() {
		t.Helper()
		paste := h.control(t, "Paste", semantic.Button)
		x := grid.Min.X + term.frame.Cursor.X*term.cellW + term.cellW/2
		y := grid.Min.Y + term.frame.Cursor.Y*term.cellH
		if paste.Min.X > x || paste.Max.X <= x || paste.Max.Y != y-8 {
			t.Fatalf("Paste %v, cursor at %d,%d grid %v", paste, x, y, grid)
		}
	}
	assertAtCursor()
	m.engine.Write([]byte("more"))
	h.frame()
	assertAtCursor()

	term.selected = false
	m.engine.Write([]byte("\033[1;1Hhello\033[999;999H"))
	h.frame()
	term.touchOrigin = f32.Pt(1, 1)
	term.touchPending = true
	term.updateTouchSelection(g, term.cellW, term.cellH)
	h.frame()
	h.control(t, "Copy", semantic.Button)
	assertAtCursor()
	if term.pasteOnly || term.anchor != 0 || term.caret != 4 {
		t.Fatal("pressing text lost the selected word")
	}
}

func TestMobileSSHPaste(t *testing.T) {
	m := newTerminalModel(t)
	v := &terminalView{session: &sessionView{a: &App{}}, terminal: m}
	for _, tc := range []struct{ in, want string }{
		{"echo  a  \r\n  b\r\n", "echo  a b"},
		{"\nfoo\rbar\n\n baz\u2028尾", "foo bar baz 尾"},
		{" a  b ", " a  b "},
	} {
		v.acceptPaste([]byte(tc.in))
		if len(m.text) != 1 || m.text[0] != tc.want {
			t.Fatalf("paste %q: %q", tc.in, m.text)
		}
		m.text = nil
	}
	v.acceptPaste([]byte("\r\n"))
	if len(m.text) != 0 {
		t.Fatal("newline-only paste submitted a command")
	}
}
