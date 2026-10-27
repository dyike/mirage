package ui

import (
	"github.com/dyike/keel/ui/el"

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
	muted := colMuted
	padding, textSize, captionSize, headingSize, hintSize := float32(8), float32(13), float32(11), float32(13), float32(12)
	if dark {
		muted = colChromeDim
		padding, textSize, captionSize, headingSize, hintSize = 4, 12, 10, 11, 11
	}
	hint := ""
	for _, preset := range videoPresetOptions {
		on := value == preset.id
		_, _, captionInk := choiceColors(on, dark)
		button := choiceControl(on, dark).ID(prefix+preset.id).Name("Video profile: "+preset.label).
			MinH(el.Dp(44)).P(padding).Gap(2).Rounded(8).Center().
			CursorPointer().Disabled(disabled).
			OnClick(func() { change(preset.id) }).Child(el.Text(preset.label).TextSize(textSize), el.Text(preset.rate).TextSize(captionSize).TextColor(captionInk))
		if on {
			hint = preset.hint
		}
		options.Child(button)
	}
	return el.Div().Gap(6).Child(
		el.Text("Video profile").TextSize(headingSize).Medium().TextColor(muted),
		options,
		el.Text(hint).TextSize(hintSize).TextColor(muted).LineHeight(1.4),
	)
}
