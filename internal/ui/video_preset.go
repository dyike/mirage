package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
)

var videoPresetOptions = []struct{ id, label, rate, hint string }{
	{connection.VideoAuto, "Auto", "Uncapped on LAN", "No extra bitrate limit on local networks. Remote links adapt to available bandwidth."},
	{connection.VideoHigh, "High Quality", "20 Mbps max", "Detailed images for fast networks. Remote links may use a lower bitrate."},
	{connection.VideoBalanced, "Balanced", "8 Mbps max", "Balances image detail and responsiveness. Remote links may use a lower bitrate."},
	{connection.VideoLowData, "Low Data", "3 Mbps max", "Reduces traffic. Moving images may look softer."},
}

// Two columns keep all four choices usable in the narrow session panel and
// compact connection forms. Semantic names distinguish them from Quality.
func videoPresetPicker(prefix, value string, dark, disabled bool, change func(string)) el.Element {
	value = (connection.Profile{VideoPreset: value}).VideoPresetKey()
	options := el.Div().Grid(2).Gap(6)
	ink, muted, bg, selected := colInk, colMuted, colField, colSurface
	if dark {
		ink, muted, bg, selected = colOnChrome, colChromeDim, colChromeKey, colChromeHi
	}
	hint := ""
	for _, preset := range videoPresetOptions {
		on := value == preset.id
		button := control().ID(prefix+preset.id).Name("Video profile: "+preset.label).
			MinH(el.Dp(44)).P(8).Gap(2).Rounded(9).Center().Bg(bg).TextColor(ink).
			CursorPointer().Selected(on).Disabled(disabled).
			OnClick(func() { change(preset.id) }).Child(el.Text(preset.label).TextSize(13), el.Text(preset.rate).TextSize(11).TextColor(muted))
		if on {
			button.Bg(selected).Border(1, theme.RGB(0x70829D))
			hint = preset.hint
		}
		options.Child(button)
	}
	return el.Div().Gap(8).Child(
		el.Text("Video profile").TextSize(13).Medium().TextColor(muted),
		options,
		el.Text(hint).TextSize(12).TextColor(muted).LineHeight(1.4),
	)
}
