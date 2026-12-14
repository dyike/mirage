//go:build (linux && !android) || (darwin && !ios)

package sessionagent

import (
	"fmt"
	"image/color"
	"io"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/vt"
	"github.com/dyike/mirage/pkg/protocol/sessionwire"
)

// The host owns terminal state, so detached output and alternate-screen apps
// can be restored without replaying old terminal queries or user input.
type screen struct {
	em               *vt.Emulator
	modes            map[ansi.Mode]bool
	title, directory string
	dirty            bool
}

func newScreen(cols, rows int) *screen {
	s := &screen{em: vt.NewEmulator(cols, rows), modes: make(map[ansi.Mode]bool), dirty: true}
	s.em.SetScrollbackSize(500)
	for i, rgb := range []uint32{0x1D2028, 0xE87979, 0x8BCF91, 0xE8CE82, 0x82AAE8, 0xC59AE8, 0x7BC7D1, 0xD8DEE9, 0x667085, 0xF39B9B, 0xAFE1AC, 0xF2DEA0, 0xA9C8FF, 0xDFB6FF, 0xA4E5ED, 0xFFFFFF} {
		s.em.SetIndexedColor(i, color.NRGBA{R: uint8(rgb >> 16), G: uint8(rgb >> 8), B: uint8(rgb), A: 255})
	}
	s.em.SetCallbacks(vt.Callbacks{
		Title: func(v string) { s.title = v }, WorkingDirectory: func(v string) { s.directory = v },
		EnableMode: func(m ansi.Mode) { s.modes[m] = true }, DisableMode: func(m ansi.Mode) { delete(s.modes, m) },
	})
	return s
}
func (s *screen) close()         { _ = s.em.InputPipe().(io.Closer).Close(); _ = s.em.Close() }
func (s *screen) write(b []byte) { _, _ = s.em.Write(b); s.dirty = true }
func (s *screen) resize(cols, rows int) {
	if s.em.Width() != cols || s.em.Height() != rows {
		s.em.Resize(cols, rows)
		s.dirty = true
	}
}
func (s *screen) snapshot() sessionwire.Message {
	em := s.em
	var b strings.Builder
	// Reset, including old scrollback. Paint with wrapping disabled so a full
	// final row cannot scroll the screen. Never replay OSC queries or shell input.
	b.WriteString("\x1bc\x1b[3J\x1b[?7l")
	if em.IsAltScreen() {
		b.WriteString("\x1b[?1049h")
	} else {
		history := em.ScrollbackLen()
		if history > 0 {
			b.WriteString("\x1b[H")
			for y := 0; y < history; y++ {
				line := make(uv.Line, em.Width())
				for x := range line {
					if c := em.ScrollbackCellAt(x, y); c != nil {
						line[x] = *c
					} else {
						line[x] = uv.EmptyCell
					}
				}
				b.WriteString(line.Render())
				b.WriteString("\r\n")
			}
		}
	}
	for y := 0; y < em.Height(); y++ {
		if y > 0 {
			b.WriteString("\r\n")
		}
		b.WriteString("\x1b[0m\x1b[2K")
		line := make(uv.Line, em.Width())
		for x := range line {
			if c := em.CellAt(x, y); c != nil {
				line[x] = *c
			} else {
				line[x] = uv.EmptyCell
			}
		}
		b.WriteString(line.Render())
	}
	b.WriteString("\x1b[0m\x1b[?7h")
	// Only input-related modes belong on the client. Origin/scroll margins and
	// other rendering modes remain exclusively in the host emulator.
	for _, mode := range []ansi.Mode{ansi.ModeCursorKeys, ansi.ModeNumericKeypad, ansi.ModeBracketedPaste, ansi.ModeMouseX10, ansi.ModeMouseNormal, ansi.ModeMouseHighlight, ansi.ModeMouseButtonEvent, ansi.ModeMouseAnyEvent, ansi.ModeMouseExtSgr, ansi.ModeMouseExtUtf8, ansi.ModeMouseExtUrxvt, ansi.ModeMouseExtSgrPixel, ansi.ModeFocusEvent} {
		if s.modes[mode] {
			b.WriteString(ansi.SetMode(mode))
		}
	}
	cursor := em.CursorPosition()
	b.WriteString(fmt.Sprintf("\x1b[%d;%dH", cursor.Y+1, cursor.X+1))
	if em.CursorHidden() {
		b.WriteString("\x1b[?25l")
	} else {
		b.WriteString("\x1b[?25h")
	}
	return sessionwire.Message{Type: "screen", Columns: em.Width(), Rows: em.Height(), Data: []byte(b.String()), Title: s.title, Directory: s.directory}
}
