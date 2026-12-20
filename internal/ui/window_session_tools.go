package ui

import (
	"runtime"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
)

// Desktop session actions share the titlebar; the remaining middle region
// still belongs to native window dragging. Disconnect never goes in overflow.
type windowSessionTools struct {
	app *App
}

type titleSessionLayout struct {
	nameWidth, size, gap, toolsWidth float32
	visibleTools                     int
	overflow                         bool
}

func titleSessionGeometry(width float32, expanded bool) titleSessionLayout {
	return titleSessionGeometryForPlatform(width, expanded, runtime.GOOS)
}

func titleSessionGeometryForPlatform(width float32, expanded bool, platform string) titleSessionLayout {
	l := titleSessionLayout{size: 30, gap: 4}
	nativeControls := float32(162)
	if platform == "darwin" {
		nativeControls = 12
	}
	rightWidth := nativeControls + 2*l.size + l.gap
	if expanded {
		// Reserve the centered name, native controls, menu toggle and exit
		// before fitting actions. Overflow takes one normal-sized slot.
		available := (width-64)/2 - 8 - rightWidth - l.gap
		slots := max(1, min(7, int((available+l.gap)/(l.size+l.gap))))
		l.visibleTools = slots
		l.overflow = slots < 7
		if l.overflow {
			l.visibleTools--
		}
		l.toolsWidth = float32(slots)*(l.size+l.gap) - l.gap
		rightWidth += l.gap + l.toolsWidth
	}
	rightWidth = max(132, rightWidth)
	l.nameWidth = min(float32(180), max(float32(8), width-2*rightWidth-16))
	return l
}

type titleSessionAction struct {
	id, label, symbol string
	selected          bool
	run               func()
}

func (s *sessionView) titleSessionActions() []titleSessionAction {
	return []titleSessionAction{
		{"display", "Display", "monitor", s.panel == "display", func() { s.toggle("display") }},
		{"zoom", "Zoom", "zoom", s.panel == "zoom", func() { s.toggle("zoom") }},
		{"keys", "Special keys", "keyboard", s.desktopKeys, s.toggleDesktopKeys},
		{"input", "Input", "trackpad", s.panel == "input", func() { s.toggle("input") }},
		{"refresh", "Refresh screen", "refresh", false, s.refresh},
		{"info", "Show connection information", "info", s.showInfo, func() { s.showInfo = !s.showInfo; s.showHelp = false; s.panel = "" }},
		{"help", "Desktop controls", "help", s.showHelp, func() { s.showHelp = !s.showHelp; s.showInfo = false; s.panel = "" }},
	}
}

func (colors sessionNavigationColors) toolButton(cx *el.Context, id, label, symbol string, selected bool, fn func()) el.Element {
	b := control().ID(id).Name(label).Selected(selected).Size(el.Dp(30)).NoShrink().Rounded(6).Center().CursorPointer().OnClick(fn).
		Hover(func(style *el.Style) { style.Bg(colors.selected) }).Child(icon(cx, symbol, 17, colors.ink))
	if selected {
		b.Bg(colors.selected)
	}
	return b
}

// Use the normal window close path so all sessions are cleaned up by App.Close.
func (a *App) windowCloseButton(cx *el.Context) el.Element {
	return a.navigationColors().toolButton(cx, "window-close", "Close Mirage", "close", false, func() {
		if w := core.CurrentWindow(); w != nil {
			w.Close()
		}
	})
}

func (v *windowSessionTools) Render(cx *el.Context) el.Element {
	a, s := v.app, v.app.sess
	if s == nil {
		return el.Div().Hidden(true)
	}
	button := a.navigationColors().toolButton
	width, _ := cx.ViewportSize()
	l := titleSessionGeometry(width, !s.hideBar && !s.connecting)
	row := el.Div().Name("Titlebar session tools").Row().Gap(l.gap).Items(el.Center).NoShrink()
	if isSSHSession(s) && !a.unifiedNavigation() {
		row.Child(button(cx, "title-settings", "Settings", "settings", a.settings != nil, a.openSettings))
		row.Child(button(cx, "title-disconnect", "Disconnect", "disconnect", false, a.disconnect))
		return row
	}
	if a.unifiedNavigation() {
		if !isSSHSession(s) && !s.connecting {
			if s.canSkydive() {
				row.Child(s.skydiveButton(cx, true), s.skydiveButton(cx, false))
			}
			open := s.panel != "" || s.showInfo || s.showHelp
			row.Child(button(cx, "title-more", "Session tools", "more", open, func() {
				if open {
					s.setToolbarHidden(true)
				} else {
					s.toggle("more")
				}
			}))
		}
		if a.externalTitlebar {
			row.Child(a.windowCloseButton(cx))
		}
		return row
	}
	if l.toolsWidth > 0 {
		tools := el.Div().Name("Desktop toolbar").Row().Gap(l.gap).NoShrink()
		for _, action := range s.titleSessionActions()[:l.visibleTools] {
			tools.Child(button(cx, "title-"+action.id, action.label, action.symbol, action.selected, action.run))
		}
		if l.overflow {
			tools.Child(button(cx, "title-more", "More tools", "more", s.panel == "more", func() { s.toggle("more") }))
		}
		row.Child(tools)
	}
	if !s.connecting {
		label := "Collapse menu"
		if s.hideBar {
			label = "Expand menu"
		}
		row.Child(button(cx, "title-menu", label, "toolbar", !s.hideBar, s.toggleDesktopMenu))
	}
	row.Child(button(cx, "title-disconnect", "Disconnect", "disconnect", false, a.disconnect))
	return row
}

func (s *sessionView) desktopOverflowTools(cx *el.Context) el.Element {
	width, _ := cx.ViewportSize()
	l := titleSessionGeometry(width, true)
	if !l.overflow {
		return nil
	}
	actions := s.titleSessionActions()[l.visibleTools:]
	menu := el.Div().Name("More session tools").Gap(6)
	for _, action := range actions {
		menu.Child(s.desktopAction(cx, "overflow-"+action.id, action.label, action.symbol, action.selected, func() {
			s.panel = ""
			action.run()
		}))
	}
	return menu
}
