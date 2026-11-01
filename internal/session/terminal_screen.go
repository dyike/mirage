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
}

func (t *Terminal) SyncScreen(scroll, columns, rows int, f *TerminalFrame) bool {
	t.Mu.Lock()
	defer t.Mu.Unlock()
	em := t.Emulator
	anyChanged := false
	if columns != f.Columns || rows != f.Rows {
		f.Cells = make([]uv.Cell, columns*rows)
		f.Versions = make([]uint64, rows)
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
