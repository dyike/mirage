package ui

import (
	"strings"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"

	"github.com/dyike/mirage/internal/privacy"
)

func (settings *settings) privacyPage(cx *el.Context) el.Element {
	width, height := cx.ViewportSize()
	w, h, radius := min(580, width-32), min(760, height-32), float32(16)
	if width < 600 {
		w, h, radius = width, height, 0
	}
	body := el.Div().Name("Privacy policy content").H(el.Dp(0)).Grow().ScrollY().Px(24).Pb(16).Gap(16)
	for _, paragraph := range strings.Split(strings.TrimSpace(privacy.Policy), "\n\n")[1:] {
		body.Child(el.Text(paragraph).TextSize(14))
	}
	return el.Div().Name("Privacy policy page").W(el.Dp(w)).H(el.Dp(h)).Rounded(radius).Bg(colGround).TextColor(colInk).Child(
		el.Div().Name("Privacy policy header").NoShrink().P(24).Pb(18).Child(el.Text("Privacy Policy").TextSize(20).Bold()),
		body,
		el.Div().Name("Privacy policy actions").NoShrink().Px(24).Pt(12).Pb(24).Row().Justify(el.End).Child(
			kit.Button("Back to Settings", func() { settings.privacy = false }).Appearance(quietButtonAppearance).Render(cx),
		),
	)
}
