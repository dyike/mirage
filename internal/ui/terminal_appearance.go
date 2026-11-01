package ui

import (
	"image/color"
	"math"
	"strconv"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/store"
)

const defaultTerminalFontSize = 16
const minTerminalFontSize = 12
const maxTerminalFontSize = 28

type terminalPalette struct{ foreground, background, selection, caret color.NRGBA }

func terminalColors(name string) terminalPalette {
	if name == "light" {
		return terminalPalette{theme.RGB(0x202732), theme.RGB(0xF5F6F8), theme.RGB(0xC6DCF5), theme.RGB(0x16684D)}
	}
	return terminalPalette{theme.RGB(0xE8EDF4), theme.RGB(0x171B22), theme.RGB(0x3C526E), theme.RGB(0x9FE0C4)}
}
func (t *terminalView) preferences() store.Preferences {
	if t.session != nil && t.session.a != nil && t.session.a.store != nil {
		return t.session.a.store.Preferences()
	}
	return store.Preferences{}
}
func (t *terminalView) fontSize() int {
	n := t.preferences().TerminalFontSize
	if n < minTerminalFontSize || n > maxTerminalFontSize {
		return defaultTerminalFontSize
	}
	return n
}
func (t *terminalView) palette() terminalPalette {
	return terminalColors(t.preferences().TerminalTheme)
}
func (s *settings) terminalAppearance() el.Element {
	size := s.prefs.TerminalFontSize
	if size < minTerminalFontSize || size > maxTerminalFontSize {
		size = defaultTerminalFontSize
	}
	button := func(id, label, text string, on, disabled bool, fn func()) el.Element {
		return choiceControl(on, false).ID(id).Name(label).Disabled(disabled).H(el.Dp(36)).MinW(el.Dp(36)).Px(10).Rounded(7).Center().CursorPointer().OnClick(fn).Child(el.Text(text).TextSize(14))
	}
	form := &editor{a: s.a}
	font := el.Div().Row().Gap(6).Child(
		button("settings-ssh-smaller", "Decrease terminal font size", "A−", false, size <= minTerminalFontSize, func() { s.prefs.TerminalFontSize = size - 1 }),
		button("settings-ssh-reset", "Reset terminal font size", strconv.Itoa(size)+" px", false, false, func() { s.prefs.TerminalFontSize = defaultTerminalFontSize }),
		button("settings-ssh-larger", "Increase terminal font size", "A+", false, size >= maxTerminalFontSize, func() { s.prefs.TerminalFontSize = size + 1 }),
	)
	colors := el.Div().Row().Gap(6).Child(
		button("settings-ssh-dark", "Dark terminal theme", "Dark", s.prefs.TerminalTheme != "light", false, func() { s.prefs.TerminalTheme = "dark" }),
		button("settings-ssh-light", "Light terminal theme", "Light", s.prefs.TerminalTheme == "light", false, func() { s.prefs.TerminalTheme = "light" }),
	)
	return form.group("SSH Terminal", form.row("Font size", font), form.row("Theme", colors), el.Text("Applies to all SSH tabs. Save to remember on this device. Click the size to reset to 16.").TextSize(12).TextColor(colMuted).P(16))
}

func terminalLuminance(c color.NRGBA) float64 {
	linear := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= .04045 {
			return x / 12.92
		}
		return math.Pow((x+.055)/1.055, 2.4)
	}
	return .2126*linear(c.R) + .7152*linear(c.G) + .0722*linear(c.B)
}
func terminalContrast(a, b color.NRGBA) float64 {
	x, y := terminalLuminance(a), terminalLuminance(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

// Repair low-contrast ANSI and true-color text after reverse/selection colors
// are applied. Blend toward black or white, keeping as much hue as possible.
func readableTerminalInk(fg, bg color.NRGBA) color.NRGBA {
	if terminalContrast(fg, bg) >= 4.5 {
		return fg
	}
	blend := func(target uint8, amount float64) color.NRGBA {
		mix := func(v uint8) uint8 { return uint8(math.Round(float64(v) + (float64(target)-float64(v))*amount)) }
		return color.NRGBA{R: mix(fg.R), G: mix(fg.G), B: mix(fg.B), A: 255}
	}
	best, least := fg, 2.0
	for _, target := range []uint8{0, 255} {
		if terminalContrast(blend(target, 1), bg) < 4.5 {
			continue
		}
		lo, hi := 0.0, 1.0
		for range 12 {
			mid := (lo + hi) / 2
			if terminalContrast(blend(target, mid), bg) >= 4.5 {
				hi = mid
			} else {
				lo = mid
			}
		}
		if hi < least {
			best, least = blend(target, hi), hi
		}
	}
	return best
}
func terminalCellColors(cell uv.Cell, p terminalPalette, selected bool) (fg, bg color.NRGBA) {
	fg, bg = p.foreground, p.background
	if cell.Style.Fg != nil {
		fg = color.NRGBAModel.Convert(cell.Style.Fg).(color.NRGBA)
	}
	if cell.Style.Bg != nil {
		bg = color.NRGBAModel.Convert(cell.Style.Bg).(color.NRGBA)
	}
	if cell.Style.Attrs&uv.AttrReverse != 0 {
		fg, bg = bg, fg
	}
	if selected {
		bg = p.selection
	}
	return readableTerminalInk(fg, bg), bg
}
