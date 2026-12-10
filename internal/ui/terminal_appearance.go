package ui

import (
	"image/color"
	"math"
	"strconv"
	"time"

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
		return t.session.a.store.PreferencesSnapshot()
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
func cursorShape(shape string) string {
	switch shape {
	case "block", "bar":
		return shape
	default:
		return "underline"
	}
}

// Theme colors remain visible on both light and dark terminal backgrounds.
var terminalCursorColors = []struct {
	value, label string
	dark, light  uint32
}{
	{"", "Theme", 0, 0},
	{"amber", "Amber", 0xFFCA6B, 0x885000},
	{"blue", "Blue", 0x83BFFF, 0x155EB1},
	{"pink", "Pink", 0xFF9DC6, 0xAA3568},
}

func cursorColor(value, themeName string) color.NRGBA {
	for _, option := range terminalCursorColors[1:] {
		if value == option.value {
			if themeName == "light" {
				return theme.RGB(option.light)
			}
			return theme.RGB(option.dark)
		}
	}
	return terminalColors(themeName).caret
}

func (s *settings) terminalAppearance(cx *el.Context) el.Element {
	size := s.prefs.TerminalFontSize
	if size < minTerminalFontSize || size > maxTerminalFontSize {
		size = defaultTerminalFontSize
	}
	save := func() {
		s.terminalPreview.caretEpoch = time.Time{}
		s.persistNow()
	}
	preview := s.terminalPreviewCard(size)
	fontBtn := func(id, label, text string, disabled bool, fn func()) el.Element {
		return secondaryButton(control().ID(id).Name(label).Disabled(disabled).H(el.Dp(32)).MinW(el.Dp(36)).Px(10).Rounded(8).Center().CursorPointer()).
			OnClick(fn).Child(el.Text(text).TextSize(13).Medium())
	}
	font := el.Div().Row().Gap(6).Child(
		fontBtn("settings-ssh-smaller", "Decrease terminal font size", "A−", size <= minTerminalFontSize, func() { s.prefs.TerminalFontSize = size - 1; save() }),
		fontBtn("settings-ssh-reset", "Reset terminal font size", strconv.Itoa(size)+" px", false, func() { s.prefs.TerminalFontSize = defaultTerminalFontSize; save() }),
		fontBtn("settings-ssh-larger", "Increase terminal font size", "A+", size >= maxTerminalFontSize, func() { s.prefs.TerminalFontSize = size + 1; save() }),
	)
	colors := segmentedTrack().Child(
		segmentControl(s.prefs.TerminalTheme != "light").ID("settings-ssh-dark").Name("Dark terminal theme").MinW(el.Dp(58)).
			OnClick(func() { s.prefs.TerminalTheme = "dark"; save() }).Child(el.Text("Dark").TextSize(13).Medium()),
		segmentControl(s.prefs.TerminalTheme == "light").ID("settings-ssh-light").Name("Light terminal theme").MinW(el.Dp(58)).
			OnClick(func() { s.prefs.TerminalTheme = "light"; save() }).Child(el.Text("Light").TextSize(13).Medium()),
	)
	shapes := segmentedTrack()
	for _, option := range []struct{ value, label string }{{"block", "Block"}, {"bar", "Bar"}, {"underline", "Underline"}} {
		shapes.Child(segmentControl(cursorShape(s.prefs.TerminalCursorShape) == option.value).
			Name(option.label + " cursor").OnClick(func() {
			s.prefs.TerminalCursorShape = option.value
			save()
		}).Child(el.Text(option.label).TextSize(13).Medium()))
	}
	width, _ := cx.ViewportSize()
	cursorColors := segmentedTrack()
	for _, option := range terminalCursorColors {
		choice := segmentControl(s.prefs.TerminalCursorColor == option.value).
			Name(option.label + " cursor color").Px(8).Row().Gap(4).OnClick(func() {
			s.prefs.TerminalCursorColor = option.value
			save()
		})
		if width >= 375 {
			choice.Child(el.Div().Size(el.Dp(9)).Rounded(5).Bg(cursorColor(option.value, s.prefs.TerminalTheme)))
		}
		cursorColors.Child(choice.Child(el.Text(option.label).TextSize(13).Medium()))
	}
	s.cursorBlink.OnChange(func(blink bool) {
		s.prefs.TerminalCursorSteady = !blink
		save()
	})
	return el.Div().Gap(20).Child(
		preview,
		settingsSection("", "Tap the size to reset to 16 px.",
			settingsControlRow("Font size", font),
			settingsControlRow("Terminal colors", colors)),
		settingsSection("Cursor", "Applies to all SSH tabs on this device.",
			settingsControlRow("Shape", shapes),
			settingsControlRow("Blink", s.cursorBlink.Render(cx)),
			settingsControlRow("Color", cursorColors)),
	)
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
