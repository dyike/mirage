package ui

import (
	"fmt"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

func rdpScalePicker(prefix string, value uint32, dark, disabled bool, change func(uint32)) el.Element {
	value = (connection.Profile{RDPScale: value}).RDPScalePercent()
	muted := colMuted
	height, textSize, headingSize, hintSize := float32(44), float32(13), float32(13), float32(12)
	hint := "Lower values show more content; higher values make text larger. Auto follows your display up to 200%. Reconnects to apply."
	if dark {
		muted = colChromeDim
		height, textSize, headingSize, hintSize = sessionControlSize, 12, 11, 11
		hint = "Auto follows your display (up to 200%). Higher values enlarge text. Reconnects to apply."
	}
	options := el.Div().Grid(3).Gap(6)
	for _, scale := range []uint32{0, 100, 125, 150, 175, 200, 250, 300, 400, 500} {
		label := fmt.Sprintf("%d%%", scale)
		if scale == 0 {
			label = "Auto"
		}
		button := choiceControl(value == scale, dark).ID(fmt.Sprintf("%s%d", prefix, scale)).Name("Windows scale: " + label).
			H(el.Dp(height)).Rounded(8).Center().CursorPointer().
			Disabled(disabled).OnClick(func() { change(scale) }).
			Child(el.Text(label).TextSize(textSize))
		options.Child(button)
	}
	return el.Div().Gap(6).Child(
		el.Text("Windows scale").TextSize(headingSize).Medium().TextColor(muted), options,
		el.Text(hint).TextSize(hintSize).TextColor(muted).LineHeight(1.4),
	)
}

func (s *sessionView) changeRDPScale(scale uint32) {
	scale = (connection.Profile{RDPScale: scale}).RDPScalePercent()
	if scale == s.conn.RDPScalePercent() {
		return
	}
	s.changeDisplayPreferences(func(profile *connection.Profile) { profile.RDPScale = scale })
}
