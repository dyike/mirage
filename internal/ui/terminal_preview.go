package ui

import (
	"image"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/session"
)

// Draw a local sample through the SSH row and cursor painters. Only the
// painting methods run here, so the preview never takes terminal input.
func (s *settings) terminalPreviewCanvas(fontSize int) el.Element {
	if s.terminalPreview == nil {
		const command = "$ echo Mirage"
		lines := []string{command, "Mirage", "$ "}
		frame := session.TerminalFrame{
			Columns: len(command), Rows: len(lines), Cursor: image.Pt(2, 2),
			Cells: make([]uv.Cell, len(command)*len(lines)), Versions: make([]uint64, len(lines)),
		}
		for i := range frame.Cells {
			frame.Cells[i] = uv.EmptyCell
		}
		for y, line := range lines {
			for x, r := range line {
				frame.Cells[y*frame.Columns+x].Content = string(r)
			}
		}
		s.terminalPreview = &terminalView{frame: frame, focused: true}
	}
	view := s.terminalPreview
	palette := terminalColors(s.prefs.TerminalTheme)
	return el.Widget(core.Func(func(g core.C) core.D {
		view.measureGrid(g, fontSize)
		size := g.Constraints.Constrain(image.Pt(g.Constraints.Max.X, view.frame.Rows*view.cellH))
		defer clip.Rect(image.Rectangle{Max: size}).Push(g.Ops).Pop()
		view.paintTerminalRows(g, fontSize, palette)
		view.paintCursor(g, s.prefs)
		return core.D{Size: size}
	})).WFull()
}

func (s *settings) terminalPreviewCard(fontSize int) el.Element {
	return el.Div().Name("Terminal preview").Bg(terminalColors(s.prefs.TerminalTheme).background).
		Border(1, colDivider).Rounded(22).Px(18).Py(14).Child(s.terminalPreviewCanvas(fontSize))
}
