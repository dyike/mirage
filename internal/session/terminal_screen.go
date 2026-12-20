package session

import (
	"image"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// TerminalFrame is a detached view of the emulator. The UI shapes and paints
// outside the network lock; unchanged rows keep their version and paint cache.
type TerminalFrame struct {
	Columns, Rows, Scroll, History int
	Cursor                         image.Point
	CursorVisible, Alt, Mouse      bool
	Cells                          []uv.Cell
	Versions                       []uint64
	Continued                      []bool // row starts with a continuation of the preceding row
}

func (t *Terminal) SyncScreen(scroll, columns, rows int, f *TerminalFrame) bool {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	em := t.Emulator
	anyChanged := false
	if columns != f.Columns || rows != f.Rows {
		f.Cells = make([]uv.Cell, columns*rows)
		f.Versions = make([]uint64, rows)
		f.Continued = make([]bool, rows)
	}
	f.Columns, f.Rows = columns, rows
	f.History = em.ScrollbackLen()
	f.Alt = em.IsAltScreen()
	f.Scroll = min(max(0, scroll), f.History)
	if f.Alt {
		f.Scroll = 0
	}
	f.Cursor = em.CursorPosition()
	f.CursorVisible = !em.CursorHidden()
	f.Mouse = len(t.mouseModes) > 0
	for y := 0; y < rows; y++ {
		changed := f.Versions[y] == 0
		idx := f.History - f.Scroll + y
		continued := !f.Alt && t.wraps.columns == columns && idx < len(t.wraps.lines) && t.wraps.lines[idx]
		if f.Continued[y] != continued {
			f.Continued[y] = continued
			changed = true
		}
		for x := 0; x < columns; x++ {
			c := uv.EmptyCell
			if x < em.Width() && y < em.Height() {
				var cell *uv.Cell
				if line := y - f.Scroll; line < 0 {
					cell = em.ScrollbackCellAt(x, f.History+line)
				} else {
					cell = em.CellAt(x, line)
				}
				if cell != nil {
					c = *cell
				}
			}
			dst := &f.Cells[y*columns+x]
			if !dst.Equal(&c) {
				*dst = c
				changed = true
			}
		}
		if changed {
			f.Versions[y]++
			anyChanged = true
		}
	}
	return anyChanged
}

func terminalMouseMode(mode ansi.Mode) bool {
	return mode == ansi.ModeMouseX10 || mode == ansi.ModeMouseNormal || mode == ansi.ModeMouseHighlight || mode == ansi.ModeMouseButtonEvent || mode == ansi.ModeMouseAnyEvent
}
func (t *Terminal) Mouse(mouse uv.MouseEvent) bool {
	return t.enqueue(func() { t.Mu.Lock(); defer t.Mu.Unlock(); t.Emulator.SendMouse(mouse) })
}

// vt reports automatic wrapping as a downward move at the right margin,
// followed by writing the first grapheme without an intervening CR. Track
// that transition rather than guessing from the length of a filled row.
type terminalWraps struct {
	columns     int
	lines       []bool
	pending     bool
	scrollStart bool
	history     int
}

func (t *Terminal) trackWrap(old, next image.Point) {
	w := &t.wraps
	if old.Y == next.Y && !w.pending {
		return
	}
	em := t.Emulator
	if em.IsAltScreen() {
		w.pending = false
		return
	}
	cols, rows, history := em.Width(), em.Height(), em.ScrollbackLen()
	if cols != w.columns || history < w.history {
		*w = terminalWraps{columns: cols}
	}
	if n := history + rows - len(w.lines); n > 0 {
		w.lines = append(w.lines, make([]bool, n)...)
	}
	// At the bottom vt scrolls by temporarily moving to the top and back.
	scrolled := w.scrollStart && old.Y == 0 && next.Y == rows-1 && old.X == next.X
	w.scrollStart = old.Y == rows-1 && next.Y == 0 && old.X == next.X
	if scrolled && history == w.history && history == em.Scrollback().MaxLines() {
		copy(w.lines, w.lines[1:])
		w.lines[len(w.lines)-1] = false
	}
	w.history = history
	at := history + next.Y
	if at < 0 || at >= len(w.lines) {
		w.pending = false
		return
	}
	if w.pending && old.Y == next.Y && next.X > 0 && next.X <= 2 {
		if first := em.CellAt(0, next.Y); first != nil && first.Width == next.X {
			w.lines[at] = true
		}
	}
	down := next.Y == old.Y+1 || scrolled
	if down {
		w.lines[at] = false
	}
	w.pending = down && next.X == cols-1 && old.X == next.X
}
