package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

const bubbleWidth, bubbleHeight = 236, 44 // dp

// selectionBubble offers Cut, Copy and Paste where a touch selection ended.
// Each sends the remote's shortcut, so they use the remote computer's
// clipboard.
func (s *sessionView) selectionBubble(cx *el.Context) el.Element {
	p, ok := s.screen.bubblePoint()
	if !ok || s.screen.touch.selecting {
		return nil
	}
	scale := cx.PixelScale()
	width, _ := cx.ViewportSize()
	x := max(8, min(width-bubbleWidth-8, p.X/scale-bubbleWidth/2))
	y := p.Y/scale - bubbleHeight - 24
	if y < 8 { // no room above the selection: below it
		y = p.Y/scale + 24
	}
	modifier := uint32(rfb.XKControlL)
	if s.conn.ShortcutKey() == connection.ShortcutCommand {
		modifier = rfb.XKSuperL
	}
	action := func(id, label string, letter rune) el.Element {
		return control().ID(id).Name(label).Grow().H(el.Dp(bubbleHeight - 8)).Rounded(8).Center().CursorPointer().
			OnClick(func() {
				s.screen.shortcut(modifier, rfb.RuneKeysym(letter))
				if s.screen.keyboard {
					s.screen.focusKeyboard()
				}
			}).
			Child(el.Text(label).TextSize(15).Medium())
	}
	return el.Div().ID("selection-bubble").Name("Selection actions").Absolute().Left(x).Top(y).
		W(el.Dp(bubbleWidth)).H(el.Dp(bubbleHeight)).Row().P(4).Gap(4).Rounded(12).Bg(colChrome).
		Border(1, theme.RGB(0x34363B)).Shadow(theme.ElevationLg).Child(
		action("bubble-cut", "Cut", 'x'),
		divider(),
		action("bubble-copy", "Copy", 'c'),
		divider(),
		action("bubble-paste", "Paste", 'v'),
	)
}

func divider() el.Element {
	return el.Div().W(el.Dp(1)).H(el.Dp(20)).Bg(theme.RGB(0x3A3D44))
}
