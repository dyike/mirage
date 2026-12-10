package ui

import (
	"image/color"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

const bubbleWidth, bubbleHeight = 268, 36 // dp

// selectionBubble offers remote editing actions in a native iOS dark Liquid
// Glass pill where a dragged touch selection ended.
func (s *sessionView) selectionBubble(cx *el.Context) el.Element {
	p, ok := s.screen.bubblePoint()
	if !ok || s.screen.touch.selecting {
		return nil
	}
	scale := cx.PixelScale()
	width, _ := cx.ViewportSize()
	padL, padR := max(10, s.a.safeLeft+8), max(10, s.a.safeRight+8)
	barWidth := min(bubbleWidth, max(0, width-padL-padR))
	x := max(padL, min(width-barWidth-padR, p.X/scale-barWidth/2))
	minY := s.a.safeTop + 12
	y := p.Y/scale - bubbleHeight - 30
	if y < minY { // no room above the selection: place cleanly below the bottom handle
		y = p.Y/scale + 30
	}
	modifier := s.editModifier()
	action := func(id, label string, keys ...uint32) el.Element {
		return control().ID(id).Name(label).Grow().H(el.Dp(bubbleHeight - 6)).Rounded(15).Center().CursorPointer().
			OnClick(func() {
				s.screen.dismissSelection()
				s.screen.chord(keys...)
				if s.screen.keyboard {
					s.screen.focusKeyboard()
				}
			}).
			Child(el.Text(label).TextSize(13).Medium().TextColor(colWhite))
	}
	return darkGlass(el.Div().ID("selection-bubble").Name("Selection actions").Absolute().Left(x).Top(y).
		W(el.Dp(barWidth)).H(el.Dp(bubbleHeight)).Row().Items(el.Center).Px(4).Gap(2).Rounded(18)).
		Shadow(theme.ElevationMd).Child(
		action("bubble-cut", "Cut", modifier, rfb.RuneKeysym('x')),
		divider(),
		action("bubble-copy", "Copy", modifier, rfb.RuneKeysym('c')),
		divider(),
		action("bubble-paste", "Paste", modifier, rfb.RuneKeysym('v')),
		divider(),
		action("bubble-delete", "Delete", rfb.XKBackSpace),
	)
}

func (s *sessionView) editModifier() uint32 {
	if s.conn.ShortcutKey() == connection.ShortcutCommand {
		return rfb.XKSuperL
	}
	return rfb.XKControlL
}

func divider() el.Element {
	return el.Div().W(el.Dp(1)).H(el.Dp(16)).NoShrink().Bg(color.NRGBA{R: 255, G: 255, B: 255, A: 28})
}
