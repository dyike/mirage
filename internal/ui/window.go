package ui

import (
	"image"
	"image/color"
	"runtime"

	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/system"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
)

// WindowContent paints outside el.Root's safe-area clip as well as inside it.
// Controls keep their safe insets; the status/home-indicator regions use the
// current page background instead of the window framework's default colour.
func (a *App) WindowContent() core.Widget {
	content := &appWindow{
		app:               a,
		content:           el.Root(a),
		checkOnActivation: runtime.GOOS == "ios" || runtime.GOOS == "android",
		onActivation:      a.activateSession,
	}
	if a.desktop {
		a.titleNavigation = true
		frame := &desktopWindowFrame{content: content}
		frame.title = kit.TitleBar("").
			Leading(&titlebarControlRegion{view: &windowNavigation{app: a}, area: &frame.navigationArea}).
			Trailing(&titlebarControlRegion{view: &windowSessionTools{app: a}, area: &frame.toolsArea})
		frame.root = el.Root(frame)
		return frame
	}
	return content
}

// Leading controls are outside kit.TitleBar's drag region.
type windowNavigation struct {
	app           *App
	sidebarExtent float32
}

func macNavigationInset() float32 {
	// AppShell leaves an 8dp gap after the native traffic lights.
	if w, ok := core.CurrentWindow().(core.NativeTitleBarControls); ok && w.NativeTitleBarInset() > 0 {
		return w.NativeTitleBarInset() + 8
	}
	return 86
}

func (v *windowNavigation) Render(cx *el.Context) el.Element {
	a := v.app
	if a.welcome {
		return el.Div().Hidden(true)
	}
	row := el.Div().Row().Gap(4).Disabled(a.editor != nil || a.prompt != nil || a.settings != nil || a.deleting != nil || a.certificate != nil || a.tunnelImport != nil)
	ink, hover := windowControlColors(a)
	if !a.unifiedNavigation() && runtime.GOOS != "darwin" {
		row.Child(el.Div().Name("Mirage brand").Px(8).Center().Child(el.Text("Mirage").TextSize(12).Medium().TextColor(ink)))
	}
	button := func(name, symbol string, on bool, click func()) el.Element {
		if symbol == "sidebar" && a.unifiedNavigation() {
			return sidebarToolbarButton(name, click)
		}
		b := control().ID("window-navigation-" + symbol).Name(name).Selected(on).Size(el.Dp(32)).NoShrink().Rounded(6).Center().CursorPointer().
			OnClick(click).OnDoubleClick(func() {}).Hover(func(style *el.Style) { style.Bg(hover) }).
			Child(icon(cx, symbol, 18, ink))
		if on {
			b.Bg(hover)
		}
		return b
	}
	if a.sess != nil {
		label := "Hide connections"
		if a.lib.sidebarCollapsed() {
			label = "Show connections"
		}
		row.Child(button(label, "sidebar", !a.lib.sidebarCollapsed(), a.lib.toggleSessionSidebar))
		if a.unifiedNavigation() {
			width, _ := cx.ViewportSize()
			// Keep the toggle beside the traffic lights. The strip follows the
			// moving divider while reserving room for tools on narrow windows.
			afterToggle := macNavigationInset() + 32 + 4
			trailing := float32(12 + 2*8 + 30 + 32) // inset, gaps, tools and drag area
			extent := v.sidebarExtent
			if runtime.GOOS == "linux" {
				// Keel places three window buttons on the right on Linux.
				afterToggle = theme.SpaceMd + 32 + 4
				trailing = 3*46 + 3*theme.SpaceMd + 30 + 32
				if a.externalTitlebar {
					trailing = 3*theme.SpaceMd + 30
					if !isSSHSession(a.sess) && !a.sess.connecting {
						trailing += 34 // Session tools and gap before the window close button.
					}
				}
				extent = a.lib.sessionSidebarExtent(cx, width)
			}
			if a.sess.canSkydive() {
				trailing += 68
			}
			available := max(0, width-afterToggle-trailing)
			const switcherW = float32(32)
			switcherPad := max(0, extent-12-switcherW-afterToggle)
			switcherPad = min(switcherPad, max(0, available-switcherW-4-64))
			row.Child(el.Div().Pl(switcherPad).Row().Items(el.Center).Child(a.titleSwitcherButton(cx)))
			afterSwitcher := afterToggle + switcherPad + switcherW + 4
			tabAvailable := max(0, width-afterSwitcher-trailing)
			tabOffset := min(max(0, extent+6-afterSwitcher), max(0, tabAvailable-64))
			row.Child(el.Div().Pl(tabOffset).Child(a.sessionTabBar(cx, max(64, tabAvailable-tabOffset))))
		} else {
			row.Child(button("Switch sessions", "sessions", a.sessionPicker, a.openSessionPicker))
		}
	} else if width, _ := cx.ViewportSize(); width >= 700 {
		label := "Hide sidebar"
		if a.lib.sidebarCollapsed() {
			label = "Show sidebar"
		}
		row.Child(button(label, "sidebar", !a.lib.sidebarCollapsed(), a.lib.toggleSessionSidebar))
	}
	return row
}

// Keep native-window actions outside the session view and its overlay root.
// The inner root receives only the space below the title bar, so dialogs and
// remote keyboard/mouse capture cannot cover or intercept window controls.
type desktopWindowFrame struct {
	content                   core.Widget
	title                     *kit.TitleBarView
	root                      core.Widget
	dragArea                  [4]float32
	centerArea                image.Rectangle
	navigationArea, toolsArea image.Rectangle
	titleHovered              bool
	hoverSensor               struct{}
}

func (f *desktopWindowFrame) app() *App {
	if content, ok := f.content.(*appWindow); ok {
		return content.app
	}
	return nil
}

// autoHideTitlebar lets active remote desktop sessions use the full window
// height (minimizing letterbox/pillarbox black bars) whenever the sidebar,
// toolbar menu, panels and dialogs are all closed, revealing the titlebar on
// top-edge hover.
func (f *desktopWindowFrame) autoHideTitlebar(app *App) bool {
	// The unified titlebar keeps session tabs reachable while tools are closed.
	if app.unifiedNavigation() {
		return false
	}
	if app == nil || app.sess == nil || app.sess.terminal != nil || app.sess.connecting {
		return false
	}
	if app.sessionPicker || app.titleSwitcherOpen || app.editor != nil || app.settings != nil || app.prompt != nil ||
		app.deleting != nil || app.certificate != nil || app.tunnelImport != nil {
		return false
	}
	s := app.sess
	return s.hideBar && s.sidebarCollapsed && s.panel == "" && !s.showInfo && !s.showHelp
}

func (f *desktopWindowFrame) titlebarVisible(app *App) bool {
	return !f.autoHideTitlebar(app) || f.titleHovered
}

// Measure the actual control boxes every frame, including during sidebar
// animation, before publishing the native titlebar double-click region.
type titlebarControlRegion struct {
	view el.View
	area *image.Rectangle
}

func (v *titlebarControlRegion) Render(cx *el.Context) el.Element {
	return el.Div().Row().NoShrink().Child(v.view.Render(cx)).Decorate(func(gtx core.C, draw func()) {
		if gtx.Enabled() {
			origin, visible := cx.PaintGeometry()
			*v.area = image.Rectangle{Min: origin, Max: origin.Add(gtx.Constraints.Max)}.Intersect(visible)
		}
		draw()
	})
}

func (*desktopWindowFrame) FillsWindow() bool { return true }

// Keep Keel's fallback frame disabled while letting its toolbars know
// the compositor already supplies the native window controls.
type decoratedWindow struct{ core.WindowControls }

func (decoratedWindow) Frameless() bool { return false }

type titleAreaWindow struct {
	core.WindowControls
	area *[4]float32
}

func (w titleAreaWindow) TitleBarArea(x, y, width, height float32) {
	*w.area = [4]float32{x, y, width, height}
}

func (w titleAreaWindow) NativeTitleBarInset() float32 {
	if native, ok := w.WindowControls.(core.NativeTitleBarControls); ok {
		return native.NativeTitleBarInset()
	}
	return 0
}

func (w titleAreaWindow) NativeGlassEnabled() bool {
	if glass, ok := w.WindowControls.(core.NativeGlassControls); ok {
		return glass.NativeGlassEnabled()
	}
	return false
}

func (w titleAreaWindow) AddGlassRegion(r core.GlassRegion) {
	if glass, ok := w.WindowControls.(core.NativeGlassControls); ok {
		glass.AddGlassRegion(r)
	}
}

func (f *desktopWindowFrame) Layout(gtx core.C) core.D {
	app := f.app()
	// Reserve the app shortcut before a focused terminal or remote canvas
	// can consume it. Drain releases too, without stealing other chords.
	if app != nil && !app.welcome && gtx.Enabled() {
		noModal := app.settings == nil && app.editor == nil && app.prompt == nil &&
			app.deleting == nil && app.certificate == nil && app.tunnelImport == nil && !app.sshNewTab && !app.sessionPicker &&
			(app.sess == nil || app.sess.sshIdentity == nil)
		for {
			ev, ok := gtx.Event(
				key.Filter{Name: ",", Required: key.ModShortcut},
				key.Filter{Name: "1", Required: key.ModShortcut},
				key.Filter{Name: "2", Required: key.ModShortcut},
				key.Filter{Name: "3", Required: key.ModShortcut},
				key.Filter{Name: "4", Required: key.ModShortcut},
				key.Filter{Name: "5", Required: key.ModShortcut},
				key.Filter{Name: "6", Required: key.ModShortcut},
				key.Filter{Name: "7", Required: key.ModShortcut},
				key.Filter{Name: "8", Required: key.ModShortcut},
				key.Filter{Name: "9", Required: key.ModShortcut},
			)
			if !ok {
				break
			}
			ke := ev.(key.Event)
			if ke.State != key.Press || !noModal {
				continue
			}
			if ke.Name == "," {
				app.closeTitleSwitcher()
				app.openSettings()
				continue
			}
			if app.unifiedNavigation() && app.sess != nil && len(ke.Name) == 1 && ke.Name[0] >= '1' && ke.Name[0] <= '9' {
				if app.selectSessionByIndex(int(ke.Name[0] - '1')) {
					app.closeTitleSwitcher()
				}
			}
		}
	}
	f.dragArea = [4]float32{}
	f.centerArea = image.Rectangle{}
	f.navigationArea, f.toolsArea = image.Rectangle{}, image.Rectangle{}
	window := core.CurrentWindow()
	if window != nil && app != nil && app.externalTitlebar {
		restore := core.SetCurrentWindow(decoratedWindow{window})
		defer restore()
	} else if window != nil && !app.useLibraryShell() {
		restore := core.SetCurrentWindow(titleAreaWindow{WindowControls: window, area: &f.dragArea})
		defer restore()
	}
	dims := f.root.Layout(gtx)
	if gtx.Enabled() {
		wasHovered := f.titleHovered
		scale := gtx.Metric.PxPerDp
		if scale <= 0 {
			scale = 1
		}
		for {
			ev, ok := gtx.Event(pointer.Filter{
				Target: &f.hoverSensor,
				Kinds:  pointer.Move | pointer.Enter | pointer.Leave | pointer.Drag | pointer.Press | pointer.Release,
			})
			if !ok {
				break
			}
			pe, ok := ev.(pointer.Event)
			if !ok {
				continue
			}
			switch pe.Kind {
			case pointer.Leave:
				if pe.Source != pointer.Touch {
					f.titleHovered = false
				}
			case pointer.Move, pointer.Enter, pointer.Drag, pointer.Press, pointer.Release:
				yDp := pe.Position.Y / scale
				if yDp <= 6 || (yDp <= 44 && (f.titleHovered || !f.autoHideTitlebar(app))) {
					f.titleHovered = true
				} else if yDp > 44 {
					f.titleHovered = false
				}
			}
		}
		if app == nil || app.sess == nil {
			f.titleHovered = false
		}
		if f.titleHovered != wasHovered {
			gtx.Execute(op.InvalidateCmd{})
		}
	}
	if !app.unifiedNavigation() && app != nil && app.sess != nil && app.sess.terminal == nil && !app.sess.connecting {
		area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
		pass := pointer.PassOp{}.Push(gtx.Ops)
		event.Op(gtx.Ops, &f.hoverSensor)
		pass.Pop()
		area.Pop()
	}
	if gtx.Enabled() {
		scale := gtx.Metric.PxPerDp
		if scale <= 0 {
			scale = 1
		}
		// The platform's double-click monitor does not consult Gio's button
		// hit testing. Explicitly exclude both control groups in its rectangle.
		left, right := f.dragArea[0], f.dragArea[0]+f.dragArea[2]
		if !f.navigationArea.Empty() {
			left = max(left, float32(f.navigationArea.Max.X)/scale)
		}
		if !f.toolsArea.Empty() {
			right = min(right, float32(f.toolsArea.Min.X)/scale)
		}
		f.dragArea[0], f.dragArea[2] = left, max(0, right-left)
	}
	if window != nil && !app.useLibraryShell() {
		a := f.dragArea
		window.TitleBarArea(a[0], a[1], a[2], a[3])
		syncNativeTitlebarControls(window, f.navigationArea, f.toolsArea, gtx.Metric.PxPerDp)
	}
	if content, ok := f.content.(*appWindow); ok {
		content.syncDesktopCapture(gtx)
	}
	if gtx.Enabled() && !app.useLibraryShell() && f.dragArea[2] > 0 && f.dragArea[3] > 0 {
		a := f.dragArea
		rect := image.Rect(gtx.Dp(unit.Dp(a[0])), gtx.Dp(unit.Dp(a[1])), gtx.Dp(unit.Dp(a[0]+a[2])), gtx.Dp(unit.Dp(a[1]+a[3])))
		regions := []image.Rectangle{rect}
		if center := f.centerArea.Intersect(rect); !center.Empty() {
			regions = []image.Rectangle{image.Rect(rect.Min.X, rect.Min.Y, center.Min.X, rect.Max.Y), image.Rect(center.Max.X, rect.Min.Y, rect.Max.X, rect.Max.Y)}
		}
		// Win32's WM_NCHITTEST reads Router.ActionAt. The action must share
		// an area with a hit node, not only a visual decorator's empty clip.
		for _, region := range regions {
			if region.Empty() {
				continue
			}
			area := clip.Rect(region).Push(gtx.Ops)
			system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
			event.Op(gtx.Ops, f)
			area.Pop()
		}
	}
	return dims
}

func (a *App) unifiedNavigation() bool {
	return a != nil && a.desktop && a.titleNavigation && (runtime.GOOS == "darwin" || runtime.GOOS == "linux")
}

func (a *App) useLibraryShell() bool {
	return a.unifiedNavigation() && !a.welcome && a.sess == nil
}

const macTitleBarHeight = kit.AppShellTitleBarHeight

func desktopTitleBarHeight() float32 {
	if runtime.GOOS == "darwin" {
		return macTitleBarHeight
	}
	return 39
}

func (f *desktopWindowFrame) Render(cx *el.Context) el.Element {
	var app *App
	if content, ok := f.content.(*appWindow); ok {
		app = content.app
		applyTheme(app.isDarkTheme())
	}
	if app.useLibraryShell() || (app != nil && app.welcome && app.externalTitlebar) {
		return el.Div().Grow().Child(el.Widget(f.content).Grow())
	}
	barHeight := desktopTitleBarHeight()
	var header *el.DivEl
	if app != nil && runtime.GOOS == "darwin" {
		header = f.macTitlebar(cx, app)
	} else if app != nil && app.unifiedNavigation() && app.sess != nil {
		colors := app.navigationColors()
		f.title.Colors(color.NRGBA{}, colors.ink, color.NRGBA{}, colors.selected)
		width, height := cx.ViewportSize()
		sidebar, line := sidebarChrome(cx, app, width, height)
		header = el.Div().NoShrink().H(el.Dp(barHeight)).Bg(colors.bar)
		if sidebar > 0 {
			header.Child(
				el.Div().Absolute().Left(0).Top(0).W(el.Dp(sidebar)).H(el.Dp(barHeight)).Bg(colSidebar),
				el.Div().Name("Titlebar sidebar divider").Absolute().Left(sidebar-1).Top(0).Bottom(0).W(el.Dp(1)).Bg(line),
				el.Div().Absolute().Left(sidebar).Right(0).Bottom(0).H(el.Dp(1)).Bg(colors.divider),
			)
		} else {
			header.Child(el.Div().Absolute().Left(0).Right(0).Bottom(0).H(el.Dp(1)).Bg(colors.divider))
		}
		header.Child(f.title.Render(cx))
	} else {
		if app != nil && app.sess != nil {
			colors := app.navigationColors()
			f.title.Colors(colors.bar, colors.ink, colors.divider, colors.selected)
		} else {
			f.title.Colors(colGround, colInk, colLine, colField)
		}
		header = el.Div().NoShrink().H(el.Dp(barHeight)).Child(f.title.Render(cx))
	}
	if content, ok := f.content.(*appWindow); ok {
		if s := content.app.sess; s != nil && !content.app.unifiedNavigation() {
			width, _ := cx.ViewportSize()
			nameWidth := titleSessionGeometry(width, !s.hideBar && !s.connecting).nameWidth
			groupWidth := nameWidth
			left := (width - groupWidth) / 2
			ink, _ := windowControlColors(content.app)
			group := el.Div().Name("Titlebar device name").W(el.Dp(nameWidth)).Center().Child(el.Text(s.conn.Title()).TextSize(13).Medium().MaxLines(1).TextColor(ink))
			header.Child(el.Div().Name("Centered session controls").Absolute().Top(0).Left(left).W(el.Dp(groupWidth)).H(el.Dp(barHeight)).Row().Items(el.Center).Child(group).
				Decorate(func(gtx core.C, draw func()) {
					if gtx.Enabled() {
						origin, visible := cx.PaintGeometry()
						f.centerArea = image.Rectangle{Min: origin, Max: origin.Add(gtx.Constraints.Max)}.Intersect(visible)
					}
					draw()
				}))
		}
	}
	if f.autoHideTitlebar(app) {
		root := el.Div().Grow().Child(el.Widget(f.content).Grow())
		if f.titlebarVisible(app) {
			header.Absolute().Top(0).Left(0).Right(0).Shadow(theme.ElevationMd)
			root.Child(header)
		}
		return root
	}
	return el.Div().Grow().Child(
		header,
		el.Widget(f.content).Grow(),
	)
}

func windowControlColors(a *App) (ink, hover color.NRGBA) {
	if a.sess != nil {
		colors := a.navigationColors()
		return colors.ink, colors.selected
	}
	return colInk, colField
}

func sidebarChrome(cx *el.Context, a *App, width, height float32) (float32, color.NRGBA) {
	if a.welcome {
		return 0, colLine
	}
	if a.sess != nil {
		return a.lib.sessionSidebarExtent(cx, width), a.navigationColors().divider
	}
	return a.lib.homeSidebarExtent(cx, width, height), colLine
}

// AppKit owns the traffic lights. Only reserve their space here; drawing a
// kit.TitleBar on macOS would add a second set of window buttons.
func (f *desktopWindowFrame) macTitlebar(cx *el.Context, a *App) *el.DivEl {
	width, height := cx.ViewportSize()
	bg := colGround
	if a.welcome {
		bg = colEditor
	}
	if a.sess != nil {
		bg = a.navigationColors().bar
	}
	bar := el.Div().Name("macOS titlebar").NoShrink().H(el.Dp(macTitleBarHeight)).Bg(bg)
	sidebar, line := sidebarChrome(cx, a, width, height)
	if sidebar > 0 {
		bar.Child(el.Div().Absolute().Left(0).Top(0).W(el.Dp(sidebar)).H(el.Dp(macTitleBarHeight)).Bg(colSidebar))
		bar.Child(el.Div().Name("Titlebar sidebar divider").Absolute().Left(sidebar - 1).Top(0).Bottom(0).W(el.Dp(1)).Bg(line))
	}
	navigation := (&titlebarControlRegion{view: &windowNavigation{app: a, sidebarExtent: sidebar}, area: &f.navigationArea}).Render(cx)
	drag := el.Div().Grow().W(el.Dp(0)).H(el.Dp(macTitleBarHeight)).Decorate(func(gtx core.C, draw func()) {
		if gtx.Enabled() {
			origin, visible := cx.PaintGeometry()
			rect := image.Rectangle{Min: origin, Max: origin.Add(gtx.Constraints.Max)}.Intersect(visible)
			px := gtx.Metric.PxPerDp
			if window := core.CurrentWindow(); window != nil {
				window.TitleBarArea(float32(rect.Min.X)/px, float32(rect.Min.Y)/px, float32(rect.Dx())/px, float32(rect.Dy())/px)
			}
		}
		draw()
	})
	bar.Child(el.Div().Row().Items(el.Center).H(el.Dp(macTitleBarHeight)).Pl(macNavigationInset()).Pr(12).Gap(8).Child(
		navigation, drag, (&titlebarControlRegion{view: &windowSessionTools{app: a}, area: &f.toolsArea}).Render(cx),
	))
	return bar
}

type appWindow struct {
	app                  *App
	content              core.Widget
	checkOnActivation    bool
	inactive             bool
	onActivation         func()
	appearanceSet        bool
	dark                 bool
	barBackground        color.NRGBA
	remoteKeyboardActive bool
	desktopWindowFocused bool
	desktopSession       *sessionView
	keyboardViewport     image.Point
	keyboardPress        struct{}
	backGesture          backGesture
}

func (*appWindow) FillsWindow() bool { return true }

func (w *appWindow) Layout(gtx core.C) core.D {
	if w.app.desktop {
		// Mobile backgrounds deliberately bleed beyond their safe area. On
		// desktop that would paint over the enclosing window title controls.
		area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
		defer area.Pop()
	}
	// Routing can change while processing input inside el.Root. Record its
	// drawing first so the backdrop uses the destination page in this frame.
	w.app.viewPx, w.app.pxPerDp = gtx.Constraints.Max, gtx.Metric.PxPerDp
	// The library owns the whole window, but the session is laid out below
	// the titlebar. Size the handshake before input can switch those roots.
	if w.app.useLibraryShell() {
		w.app.viewPx.Y = max(0, w.app.viewPx.Y-gtx.Dp(unit.Dp(desktopTitleBarHeight())))
	}
	if w.app.desktop && w.app.autoConnect != nil && w.app.viewPx.X > 0 && w.app.viewPx.Y > 0 {
		w.app.startAutoConnect()
	}
	focused := true
	if win := core.CurrentWindow(); win != nil {
		focused = win.Focused()
		if si, ok := win.(interface{ SafeInsets() window.SafeInsets }); ok {
			in := si.SafeInsets()
			w.app.safeTop, w.app.safeBottom, w.app.safeLeft, w.app.safeRight = in.Top, in.Bottom, in.Left, in.Right
		}
	}
	w.activationChanged(focused)
	w.handleBack(gtx)
	if s := w.app.sess; w.app.desktop && s != nil && !s.connecting {
		s.screen.desktopFocusOnly = true
		if gtx.Enabled() {
			s.screen.canvasPressed = false
		}
	}
	recording := op.Record(gtx.Ops)
	inputArea := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &w.keyboardPress)
	settingsOpen := w.app.settings != nil
	dims := w.content.Layout(gtx)
	inputArea.Pop()
	content := recording.Stop()
	// Modal teardown can clear the focus requested during terminal layout.
	if s := w.app.sess; settingsOpen && w.app.settings == nil && w.app.desktop && s != nil && s.terminalView != nil && gtx.Enabled() {
		gtx.Execute(key.FocusCmd{Tag: s.terminalView})
	}
	w.keepRemoteKeyboard(gtx)
	w.syncDesktopCapture(gtx)
	sessionActive := w.app.sess != nil
	dark := sessionActive || w.app.isDarkTheme()
	width := float32(gtx.Metric.PxToDp(gtx.Constraints.Max.X))
	height := float32(gtx.Metric.PxToDp(gtx.Constraints.Max.Y))
	fullForm := false
	bg := colEditor
	if sessionActive {
		if w.app.sess.terminalView != nil {
			bg = w.app.sess.terminalView.palette().background
			dark = w.app.store.Preferences().TerminalTheme != "light"
		} else {
			bg = black
		}
	}
	if fullForm {
		bg = colEditor
	}
	paint.Fill(gtx.Ops, bg)
	if sidebar := w.app.lib.sidebarMotion.Get(); !sessionActive && !w.app.welcome && sidebar > 0 {
		// The drawing origin is already shifted into the safe area. Extend
		// this background strip beyond it on the left, top and bottom; the
		// framebuffer clips it to the physical screen.
		const extent = 1 << 20
		edge := gtx.Dp(unit.Dp(sidebar))
		strip := clip.Rect(image.Rect(-extent, -extent, edge, extent)).Push(gtx.Ops)
		paint.Fill(gtx.Ops, colSidebar)
		strip.Pop()
		if !w.app.splitLibrary(width) {
			scrimArea := clip.Rect(image.Rect(edge, -extent, extent, extent)).Push(gtx.Ops)
			paint.Fill(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 72})
			scrimArea.Pop()
		}
	}
	// el.Modal dims only the safe content rectangle. Paint the same scrims
	// behind that content too, so the exposed status/home-indicator regions
	// match it. The opaque page then replaces this underlay inside el.Root;
	// it is not dimmed twice and the dialog itself keeps its normal colour.
	// These correspond to the modal layers declared by App.Render.
	for _, open := range [...]bool{w.app.editor != nil && !fullForm, w.app.prompt != nil, w.app.settings != nil && !fullForm, w.app.deleting != nil, w.app.certificate != nil} {
		if open {
			paint.Fill(gtx.Ops, theme.Scrim)
			// Older Android versions paint their own system-bar backgrounds.
			// Match the scrim as well as the undimmed page behind it.
			a := uint32(theme.Scrim.A)
			blend := func(fg, base uint8) uint8 { return uint8((uint32(fg)*a + uint32(base)*(255-a) + 127) / 255) }
			bg = color.NRGBA{R: blend(theme.Scrim.R, bg.R), G: blend(theme.Scrim.G, bg.G), B: blend(theme.Scrim.B, bg.B), A: 255}
		}
	}
	if w.app.isPhoneLayout(width, height) && (w.app.settings != nil || w.app.editor != nil) {
		const extent = 1 << 20
		bottomSafe := clip.Rect(image.Rect(-extent, gtx.Constraints.Max.Y, extent, extent)).Push(gtx.Ops)
		paint.Fill(gtx.Ops, colEditor)
		bottomSafe.Pop()
	}
	if w.app.unifiedNavigation() {
		dark = w.app.isDarkTheme()
	}
	content.Add(gtx.Ops)
	w.addBackGesture(gtx)
	if !w.appearanceSet || w.barBackground != bg {
		w.barBackground = bg
		if w.app.systemBars != nil {
			w.app.systemBars(bg)
		}
	}
	if !w.appearanceSet || w.dark != dark {
		w.appearanceSet, w.dark = true, dark
		if w.app.appearance != nil {
			w.app.appearance(dark)
		}
	}
	return dims
}

// activationChanged checks mobile connections on return; healthy sessions
// keep their transport and decoder. Native background leases expire separately.
func (w *appWindow) activationChanged(focused bool) {
	if !w.checkOnActivation {
		return
	}
	if !focused {
		w.inactive = true
		return
	}
	if !w.inactive {
		return
	}
	w.inactive = false
	if w.onActivation != nil {
		w.onActivation()
	}
}

// el.Root clears focus on background presses and local buttons can take it.
// Reclaim only the remote keyboard, after all root/overlay focus commands have
// been applied. A parent hit area observes presses without grabbing gestures.
func (w *appWindow) keepRemoteKeyboard(gtx core.C) {
	if !gtx.Enabled() {
		return
	}
	pressed := false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &w.keyboardPress, Kinds: pointer.Press | pointer.Release})
		if !ok {
			break
		}
		if ev, ok := ev.(pointer.Event); ok && ev.Kind == pointer.Press {
			pressed = true
		}
	}
	a := w.app
	s := a.sess
	if s != nil && s.terminalView != nil {
		t := s.terminalView
		keep := s.imagePreview == nil && !a.desktop && t.keyboard && s.sshEnded == "" && a.editor == nil && a.prompt == nil && a.settings == nil && a.deleting == nil && a.certificate == nil && s.sshIdentity == nil && !a.sshNewTab
		if window := core.CurrentWindow(); window != nil && !window.Focused() {
			keep = false
		}
		if a.softwareKeyboardActive != keep {
			a.softwareKeyboardActive = keep
			if a.softwareKeyboard != nil {
				a.softwareKeyboard(keep)
			}
		}
		if keep && (!w.remoteKeyboardActive || pressed || !gtx.Source.Focused(t)) {
			gtx.Execute(key.FocusCmd{Tag: t})
			gtx.Execute(key.SoftKeyboardCmd{Show: true})
		}
		w.remoteKeyboardActive = keep
		return
	}
	if a.desktop {
		windowFocused := true
		if window := core.CurrentWindow(); window != nil {
			windowFocused = window.Focused()
		}
		justActivated := windowFocused && !w.desktopWindowFocused
		w.desktopWindowFocused = windowFocused
		if s != nil && !s.connecting {
			scr := s.screen
			newSession := w.desktopSession != s
			w.desktopSession = s
			noOverlay := a.settings == nil && a.editor == nil && a.prompt == nil && a.deleting == nil && a.certificate == nil && a.tunnelImport == nil && !a.sessionPicker && !a.titleSwitcherOpen && s.sidebarCollapsed && s.panel == ""
			if scr.canvasPressed {
				// Reapply only this real canvas press after el.Root's background
				// focus clearing; toolbar/side-panel clicks must never do this.
				gtx.Execute(key.FocusCmd{Tag: scr})
			} else if pressed {
				scr.refocusing, scr.kbdPending = false, false
				if gtx.Source.Focused(scr) {
					gtx.Execute(key.FocusCmd{})
				}
			} else if windowFocused && noOverlay && (s.skydive == nil || s.skydive.text == nil) && (justActivated || newSession) && !gtx.Source.Focused(scr) {
				// Auto-focus the remote desktop when the window activates or a
				// session connects so the user doesn't drop their first keystrokes.
				gtx.Execute(key.FocusCmd{Tag: scr})
			}
		} else {
			w.desktopSession = nil
		}
		return
	}
	keep := s != nil && !s.connecting && (s.screen.keyboard || a.desktop && s.screen.refocusing) &&
		!(s.panel == "input" && s.inputSwitchEdit.open) &&
		a.editor == nil && a.prompt == nil && a.settings == nil && a.deleting == nil && a.certificate == nil && !a.titleSwitcherOpen
	if window := core.CurrentWindow(); window != nil && !window.Focused() {
		keep = false
	}
	// Focus belongs to the expanded key dock on every platform. The native
	// composition policy is only needed for software text input.
	software := keep && s.screen.textEvents
	if a.softwareKeyboardActive != software {
		a.softwareKeyboardActive = software
		if a.softwareKeyboard != nil {
			a.softwareKeyboard(software)
		}
	}
	// The OS may dismiss its keyboard while the app is inactive without
	// changing Gio's focused tag. Restore the expanded dock on activation too.
	restore := keep && !w.remoteKeyboardActive
	// Native keyboard dismissal and rotation can resize the content while
	// leaving Gio's focus tag intact. Reassert the expanded dock's intent on
	// that transition, without repeatedly restarting the IME on video frames.
	resized := keep && w.keyboardViewport != gtx.Constraints.Max
	w.keyboardViewport = gtx.Constraints.Max
	w.remoteKeyboardActive = keep
	if keep && (restore || pressed || !gtx.Source.Focused(s.screen)) {
		s.screen.focusKeyboard()
		s.screen.applyKeyboard(gtx)
	} else if resized && software {
		gtx.Execute(key.SoftKeyboardCmd{Show: true})
	}
}

// Run after local roots have resolved focus, including the outer titlebar root.
// Pending focus requests are never authority to intercept the local keyboard.
func (w *appWindow) syncDesktopCapture(gtx core.C) {
	a := w.app
	if !a.desktop || !gtx.Enabled() {
		return
	}
	s := a.sess
	if s == nil || s.connecting {
		return
	}
	scr := s.screen
	active := gtx.Source.Focused(scr) && a.settings == nil && a.editor == nil && a.prompt == nil && a.deleting == nil && a.certificate == nil && !a.titleSwitcherOpen
	if window := core.CurrentWindow(); window != nil && !window.Focused() {
		active = false
	}
	if !active {
		scr.refocusing, scr.kbdPending = false, false
		if scr.focused {
			scr.releaseAll()
		}
	}
	scr.focused = active
	if scr.keyboardCapture != nil {
		scr.keyboardCapture(active)
	}
}
