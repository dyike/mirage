package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"image/color"
)

// Terminals keep their tabs; remote desktops retain their full-bleed canvas.
func (s *sessionView) sessionHeader(cx *el.Context, center el.Element) el.Element {
	bar := el.Div().Name("Session navigation").Row().NoShrink().H(el.Dp(44)).Px(8).Pl(52).Pr(52).Gap(6).Items(el.Center).Bg(colChrome).TextColor(colOnChrome)
	if s.a.desktop && !s.a.titleNavigation {
		bar.Child(s.a.lib.sessionSidebarToggle(cx))
	}
	return bar.Child(el.Div().W(el.Dp(0)).Grow().Child(center))
}

func (s *sessionView) sessionCorners(cx *el.Context) el.Element {
	button := func(name, glyph string, fn func()) el.Element {
		face := el.Div().Size(el.Dp(28)).Rounded(8).Center()
		if s.hasRemoteNavigation() {
			face.Bg(color.NRGBA{R: 88, G: 92, B: 98, A: 180})
		}
		return control().Name(name).Size(el.Dp(40)).Center().CursorPointer().OnClick(fn).Child(face.Child(icon(cx, glyph, 18, colOnChrome)))
	}
	bar := el.Div().Absolute().Top(2).Left(4).Right(4).Row().Justify(el.SpaceBetween).Child(button("Switch sessions", "sidebar", func() { s.a.sessionPicker = true }))
	if !s.a.desktop || !s.a.titleNavigation {
		bar.Child(button("Disconnect", "disconnect", s.a.disconnect))
	}
	return bar
}
func sessionDockRow(name string, keys el.Element, trailing ...el.Element) *el.DivEl {
	return el.Div().Name(name).Row().Items(el.Center).NoShrink().H(el.Dp(keyRowHeight)).Px(4).Gap(2).Bg(colChrome).
		Child(el.Div().W(el.Dp(0)).Grow().ScrollX().Child(keys)).Child(trailing...)
}
func (s *sessionView) hasRemoteNavigation() bool {
	return !s.a.desktop && (s.conn.Proto == connection.ProtocolVNC || s.conn.Proto == connection.ProtocolRDP || s.conn.Proto == connection.ProtocolMac)
}
