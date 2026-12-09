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
	padX := float32(24)
	if width < 600 {
		w, h, radius, padX = width, height, 0, 16
	}

	paragraphs := strings.Split(strings.TrimSpace(privacy.Policy), "\n\n")
	if len(paragraphs) > 1 {
		paragraphs = paragraphs[1:]
	}

	body := el.Div().Name("Privacy policy content").H(el.Dp(0)).Grow().ScrollY().Px(padX).Pb(16).Gap(16)
	sections := el.Div().Rounded(12).Bg(colSurface).Border(1, colLine)
	sectionCount := 0

	for i := 0; i < len(paragraphs); i++ {
		p := strings.TrimSpace(paragraphs[i])
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "Effective date:") {
			body.Child(el.Text(p).TextSize(12.5).Medium().TextColor(colMuted).Pl(2))
			continue
		}
		// Short title without trailing punctuation introduces the next body paragraph.
		isHeading := len(p) < 60 && !strings.HasSuffix(p, ".") && i+1 < len(paragraphs)
		if isHeading {
			if sectionCount > 0 {
				sections.Child(el.Div().H(el.Dp(1)).Ml(16).Bg(colDivider))
			}
			sectionCount++
			sections.Child(el.Div().P(16).Gap(6).Child(
				el.Text(p).TextSize(15).Bold().TextColor(colInk),
				el.Text(strings.TrimSpace(paragraphs[i+1])).TextSize(13.5).TextColor(colMuted).LineHeight(1.55),
			))
			i++
			continue
		}
		// Lead overview paragraph before the grouped sections.
		body.Child(el.Div().P(16).Rounded(12).Bg(colSurface).Border(1, colLine).Child(
			el.Text(p).TextSize(14).TextColor(colInk).LineHeight(1.55),
		))
	}
	if sectionCount > 0 {
		body.Child(sections)
	}

	page := el.Div().Name("Privacy policy page").W(el.Dp(w)).H(el.Dp(h)).Rounded(radius).Bg(colGround).TextColor(colInk).Child(
		settings.header(cx, "Privacy policy header", "Privacy Policy"),
		body,
		el.Div().Name("Privacy policy actions").NoShrink().Px(padX).Pt(12).Pb(24).Row().Justify(el.End).Child(
			kit.Button("Back to Settings", func() { settings.privacy = false }).Variant(kit.ButtonSecondary).Appearance(quietButtonAppearance).Render(cx),
		),
	)
	page.Decorate(func(gtx core.C, draw func()) {
		draw()
		settings.observeEdgeSwipeBack(gtx, func() { settings.privacy = false })
	})
	return page
}
