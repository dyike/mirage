package ui

import (
	"strings"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/privacy"
)

func (settings *settings) privacyPage(cx *el.Context) el.Element {
	width, _ := cx.ViewportSize()
	padX := float32(20)
	if width < 600 {
		padX = 16
	}

	paragraphs := strings.Split(strings.TrimSpace(privacy.Policy), "\n\n")
	if len(paragraphs) > 1 {
		paragraphs = paragraphs[1:]
	}

	body := el.Div().Name("Privacy policy content").H(el.Dp(0)).Grow().ScrollY().Pl(padX + settings.a.safeLeft).Pr(padX + settings.a.safeRight).Pb(16 + settings.a.safeBottom).Gap(16)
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

	back := func() { settings.privacy = false }
	page := settings.sheetFrame(cx, "Privacy policy page",
		settings.sheetNavHeader(cx, "Privacy policy header", "Privacy Policy", back),
		body,
	)
	return el.Div().Decorate(func(gtx core.C, draw func()) {
		draw()
		settings.observeEdgeSwipeBack(gtx, back)
	}).Child(page)
}
