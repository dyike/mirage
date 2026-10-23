package ui

import (
	"fmt"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/connection"
)

func rdpScalePicker(prefix string, value uint32, dark, disabled bool, change func(uint32)) el.Element {
	value = (connection.Profile{RDPScale: value}).RDPScalePercent()
	ink, muted, bg, selected := colInk, colMuted, colField, colSurface
	if dark {
		ink, muted, bg, selected = colOnChrome, colChromeDim, colChromeKey, colChromeHi
	}
	options := el.Div().Grid(3).Gap(6)
	for _, scale := range []uint32{0, 100, 125, 150, 175, 200, 250, 300, 400, 500} {
		label := fmt.Sprintf("%d%%", scale)
		if scale == 0 {
			label = "Auto"
		}
		button := control().ID(fmt.Sprintf("%s%d", prefix, scale)).Name("Windows scale: " + label).
			H(el.Dp(44)).Rounded(9).Center().Bg(bg).TextColor(ink).CursorPointer().
			Selected(value == scale).Disabled(disabled).OnClick(func() { change(scale) }).
			Child(el.Text(label).TextSize(13))
		if value == scale {
			button.Bg(selected).Border(1, theme.RGB(0x70829D))
		}
		options.Child(button)
	}
	return el.Div().Gap(8).Child(
		el.Text("Windows scale").TextSize(13).Medium().TextColor(muted), options,
		el.Text("Lower values show more content; higher values make text larger. Auto follows your display up to 200%. Reconnects to apply.").TextSize(12).TextColor(muted).LineHeight(1.4),
	)
}

func (s *sessionView) changeRDPScale(scale uint32) {
	scale = (connection.Profile{RDPScale: scale}).RDPScalePercent()
	if scale == s.conn.RDPScalePercent() {
		return
	}
	s.changeDisplayPreferences(func(profile *connection.Profile) { profile.RDPScale = scale })
}
