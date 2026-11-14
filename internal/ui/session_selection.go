package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

const bubbleWidth, bubbleHeight = 312, 44 // dp

// selectionBubble offers remote editing actions where a touch selection ended.
// Delete uses Backspace to remove the selection without changing the clipboard.
func (s *sessionView) selectionBubble(cx *el.Context) el.Element {
	p, ok := s.screen.bubblePoint()
	if !ok || s.screen.touch.selecting {
		return nil
	}
	scale := cx.PixelScale()
	width, _ := cx.ViewportSize()
	barWidth := min(bubbleWidth, max(0, width-16))
	x := max(8, min(width-barWidth-8, p.X/scale-barWidth/2))
	y := p.Y/scale - bubbleHeight - 24
	if y < 8 { // no room above the selection: below it
		y = p.Y/scale + 24
	}
	modifier := uint32(rfb.XKControlL)
	if s.conn.ShortcutKey() == connection.ShortcutCommand {
		modifier = rfb.XKSuperL
	}
	action := func(id, label string, keys ...uint32) el.Element {
		return control().ID(id).Name(label).Grow().H(el.Dp(bubbleHeight - 8)).Rounded(8).Center().CursorPointer().
			OnClick(func() {
				s.screen.dismissSelection()
				s.screen.chord(keys...)
				if s.screen.keyboard {
					s.screen.focusKeyboard()
				}
			}).
			Child(el.Text(label).TextSize(15).Medium())
	}
	return el.Div().ID("selection-bubble").Name("Selection actions").Absolute().Left(x).Top(y).
		W(el.Dp(barWidth)).H(el.Dp(bubbleHeight)).Row().P(4).Gap(4).Rounded(12).Bg(colChrome).
		Border(1, theme.RGB(0x34363B)).Shadow(theme.ElevationLg).Child(
		action("bubble-cut", "Cut", modifier, rfb.RuneKeysym('x')),
		divider(),
		action("bubble-copy", "Copy", modifier, rfb.RuneKeysym('c')),
		divider(),
		action("bubble-paste", "Paste", modifier, rfb.RuneKeysym('v')),
		divider(),
		action("bubble-delete", "Delete", rfb.XKBackSpace),
	)
}

func divider() el.Element {
	return el.Div().W(el.Dp(1)).H(el.Dp(20)).Bg(theme.RGB(0x3A3D44))
}
