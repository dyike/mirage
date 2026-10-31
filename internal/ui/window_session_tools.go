package ui

import (
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
)

// Windows session actions share the titlebar; the remaining middle region
// still belongs to native window dragging. Disconnect never goes in overflow.
type windowSessionTools struct {
	app *App
}

func titleSessionGeometry(width float32, expanded bool) (nameWidth, size, gap, toolsWidth float32) {
	size, gap = 30, 3
	if width < 1000 {
		size, gap = 16, 0
	}
	if expanded {
		toolsWidth = 7*size + 6*gap + 8
	}
	rightWidth := float32(162) + 2*size + gap
	if expanded {
		rightWidth += toolsWidth
	}
	nameWidth = min(float32(180), max(float32(8), width-2*rightWidth-16))
	return
}

func (v *windowSessionTools) Render(cx *el.Context) el.Element {
	a, s := v.app, v.app.sess
	if s == nil {
		return el.Div().Hidden(true)
	}
	width, _ := cx.ViewportSize()
	_, size, gap, toolsWidth := titleSessionGeometry(width, !s.hideBar && !s.connecting)
	row := el.Div().Name("Titlebar session tools").Row().Gap(gap).Items(el.Center)
	button := func(id, label, symbol string, selected bool, fn func()) el.Element {
		b := control().ID(id).Name(label).Selected(selected).W(el.Dp(size)).H(el.Dp(30)).Rounded(6).Center().CursorPointer().OnClick(fn).
			Hover(func(style *el.Style) { style.Bg(theme.SubtleHover) }).Child(icon(cx, symbol, 17, theme.Text))
		if selected {
			b.Bg(theme.SubtleHover)
		}
		return b
	}
	if toolsWidth > 0 {
		tools := el.Div().Name("Desktop toolbar").Row().Gap(gap).Child(
			button("title-display", "Display", "monitor", s.panel == "display", func() { s.toggle("display") }),
			button("title-zoom", "Zoom", "zoom", s.panel == "zoom", func() { s.toggle("zoom") }),
			button("title-keys", "Special keys", "keyboard", s.desktopKeys, func() { s.desktopKeys = !s.desktopKeys }),
			button("title-input", "Input", "trackpad", s.panel == "input", func() { s.toggle("input") }),
			button("title-refresh", "Refresh screen", "refresh", false, s.refresh),
			button("title-info", "Show connection information", "info", s.showInfo, func() { s.showInfo = !s.showInfo; s.showHelp = false; s.panel = "" }),
			button("title-help", "Desktop controls", "help", s.showHelp, func() { s.showHelp = !s.showHelp; s.showInfo = false; s.panel = "" }),
		)
		row.Child(tools)
	}
	if !s.connecting {
		label := "Collapse menu"
		if s.hideBar {
			label = "Expand menu"
		}
		row.Child(button("title-menu", label, "toolbar", !s.hideBar, s.toggleDesktopMenu))
	}
	row.Child(button("title-disconnect", "Disconnect", "disconnect", false, a.disconnect))
	return row
}
