package ui

import (
	"strings"

	"github.com/dyike/keel/ui/core"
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
	page := el.Div().Name("Privacy policy page").W(el.Dp(w)).H(el.Dp(h)).Rounded(radius).Bg(colGround).TextColor(colInk).Child(
		settings.header(cx, "Privacy policy header", "Privacy Policy"),
		body,
		el.Div().Name("Privacy policy actions").NoShrink().Px(24).Pt(12).Pb(24).Row().Justify(el.End).Child(
			kit.Button("Back to Settings", func() { settings.privacy = false }).Appearance(quietButtonAppearance).Render(cx),
		),
	)
	page.Decorate(func(gtx core.C, draw func()) {
		draw()
		settings.observeEdgeSwipeBack(gtx, func() { settings.privacy = false })
	})
	return page
}
