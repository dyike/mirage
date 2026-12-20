package ui

import (
	"image/color"
	"runtime"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/nativefield"
)

func (a *App) localField(cx *el.Context, id string, value *string, in *el.InputEl, s nativefield.Style, submit func()) el.Element {
	in.ID(id).Bind(value).Name(s.Label).Placeholder(s.Hint)
	if !s.Dark && activeDarkTheme {
		s.Dark = true
	}
	if !s.Transparent && s.Background.A == 0 {
		s.Background = colSurface
	}
	if !s.Disabled && (runtime.GOOS == "android" || runtime.GOOS == "ios") {
		// Once UIKit takes over, release the underlying Gio editor. Otherwise
		// it can reopen the keyboard when the native field resigns on Done.
		if runtime.GOOS == "ios" && s.ScrollableForm && nativefield.Focused(id) && cx.Focused(id) {
			cx.Focus("")
		}
		if s.Transparent && (nativefield.Focused(id) || (runtime.GOOS == "ios" && value != nil && *value != "")) {
			in.TextColor(color.NRGBA{})
			if runtime.GOOS == "android" || (value != nil && *value != "") {
				in.Placeholder("")
			}
		}
		in.Decorate(func(g core.C, draw func()) {
			draw()
			nativefield.Mark(g, id, value, s, cx.Focused(id), submit)
		})
	}
	return in
}
