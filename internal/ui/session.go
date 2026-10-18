package ui

import (
	"fmt"
	"image"
	"image/color"
	"runtime"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
	"github.com/dyike/mirage/internal/session"
)

// session is one open connection: the remote screen, full bleed, with a
// floating toolbar, its panels and the special-key bar.
type sessionView struct {
	a      *App
	conn   connection.Profile
	client *session.Client
	screen *screen
	cancel func()

	connecting bool
	name       string
	size       image.Point
	layout     *rfb.DisplayLayout
	started    time.Time

	rateFrames int
	rateAt     time.Time
	rate       float64

	panel       string // "", "input", "display", "zoom"
	showInfo    bool
	media       rfb.MediaDiagnostics
	serverScale bool
	hideBar     bool
	barPosition f32.Point // horizontal centre and top edge, in dp
	barPlaced   bool
	barDrag     toolbarDrag
	showFn      bool
	password    string
	next        *connection.Profile
	notice      string
}

func (s *sessionView) Render(cx *el.Context) el.Element {
	s.screen.keyboardInset = 0
	s.screen.keyboardTopInset = 0
	bar := s.toolbarGeometry(cx)
	if !s.hideBar && bar.at.Y <= 56 {
		s.screen.keyboardTopInset = int((bar.at.Y + bar.size.Y + 12) * cx.PixelScale())
	}
	if s.screen.keyboard {
		inset := float32(58 + 12) // special-key bar and a little caret clearance
		if s.showFn {
			inset += 64
		}
		s.screen.keyboardInset = int(inset * cx.PixelScale())
	}
	root := el.Div().Grow().Bg(color.NRGBA{A: 255}).TextColor(colOnChrome)
	if s.connecting {
		return root.Center().Gap(16).Child(
			kit.Spinner().Render(cx),
			el.Text("Connecting to "+s.conn.Title()+"…").TextSize(15),
			control().ID("cancel-connect").Px(18).H(el.Dp(40)).Rounded(10).Bg(colChromeKey).Center().CursorPointer().
				Name("Cancel").OnClick(s.a.disconnect).Child(el.Text("Cancel").TextSize(15)),
		)
	}
	if now := time.Now(); now.Sub(s.rateAt) >= time.Second {
		n := s.screen.stats()
		s.rate = float64(n-s.rateFrames) / now.Sub(s.rateAt).Seconds()
		s.rateFrames, s.rateAt = n, now
	}
	root.Child(el.Widget(s.screen).Grow())
	root.Child(s.connectionInfo(cx))
	root.Child(s.floatingToolbar(cx, bar))
	if s.screen.keyboard {
		root.Child(el.Div().Absolute().Bottom(0).Left(0).Right(0).Child(s.keyBar(cx)))
	} else {
		if s.hintVisible() {
			root.Child(el.Div().Absolute().Bottom(80).Left(0).Right(0).Row().Justify(el.Center).Child(s.hint()))
		}
		root.Child(s.keyboardButton(cx))
	}
	if s.notice != "" {
		width, _ := cx.ViewportSize()
		root.Child(el.Div().Absolute().Top(80).Left(0).Right(0).Row().Justify(el.Center).Child(
			el.Div().Row().MaxW(el.Dp(width-24)).P(12).Gap(12).Rounded(10).Bg(colChrome).Child(el.Text(s.notice).TextSize(13), control().Size(el.Dp(24)).Center().CursorPointer().Name("Dismiss session message").OnClick(func() { s.notice = "" }).Child(icon(cx, "close", 14, colOnChrome))),
		))
	}
	switch s.panel {
	case "display":
		cx.Overlay("display", el.Anchored("tb-display", s.displayPanel(cx)).Placement(el.Bottom, el.Center).
			Offset(10).OnDismiss(func() { s.panel = "" }))
	case "input":
		cx.Overlay("input", el.Anchored("tb-input", s.inputPanel(cx)).Placement(el.Bottom, el.Center).
			Offset(10).OnDismiss(func() { s.panel = "" }))
	case "zoom":
		cx.Overlay("zoom", el.Anchored("tb-zoom", s.zoomPanel(cx)).Placement(el.Bottom, el.Center).
			Offset(10).OnDismiss(func() { s.panel = "" }))
	}
	return root
}

// tool is a 44 dp toolbar button.
func (s *sessionView) tool(cx *el.Context, id, name, ic string, on bool, fn func()) el.Element {
	b := control().ID(id).Size(el.Dp(44)).NoShrink().Rounded(11).Center().CursorPointer().Name(name).Selected(on).OnClick(fn).
		Child(icon(cx, ic, 22, colOnChrome))
	if on {
		b.Bg(colChromeHi)
	}
	return b
}

func (s *sessionView) toolbar(cx *el.Context, box toolbarBox) el.Element {
	modeIcon := "trackpad"
	if s.screen.mode == modeTouch {
		modeIcon = "hand"
	}
	bar := el.Div().ID("session-toolbar").Name("Session toolbar").Row().W(el.Dp(box.size.X)).H(el.Dp(56)).Px(6).Gap(2).ScrollX().Rounded(16).Bg(colChrome).Border(1, theme.RGB(0x2E3034)).Shadow(theme.ElevationLg).Child(
		control().ID("tb-drag").Name("Move toolbar").Size(el.Dp(44)).NoShrink().Rounded(11).Center().Cursor(pointer.CursorGrab).
			DragAccept(acceptToolbarDrag).OnDrag(s.dragToolbar(cx, box)).Child(el.Div().Disabled(true).Child(icon(cx, "grip", 22, colChromeDim))),
	)
	return bar.Child(
		s.tool(cx, "tb-input", "Input mode", modeIcon, s.panel == "input", func() { s.toggle("input") }),
		s.tool(cx, "tb-display", "Display settings", "monitor", s.panel == "display", func() { s.toggle("display") }),
		s.tool(cx, "tb-zoom", "Zoom", "zoom", s.panel == "zoom", func() { s.toggle("zoom") }),
		s.tool(cx, "tb-refresh", "Refresh screen", "refresh", false, s.refresh),
		s.tool(cx, "tb-close", "Disconnect", "disconnect", false, s.a.disconnect),
		s.tool(cx, "tb-hide", "Hide toolbar", "hide-toolbar", false, func() { s.setToolbarHidden(true) }),
	)
}

func (s *sessionView) toggle(p string) {
	if s.panel == p {
		s.panel = ""
	} else {
		s.panel = p
	}
	if s.screen.keyboard {
		s.screen.focusKeyboard()
	}
}

func (s *sessionView) displayPanel(cx *el.Context) el.Element {
	label := func(t string) el.Element { return el.Text(t).TextSize(12).TextColor(colChromeDim) }
	width, height := cx.ViewportSize()
	panel := el.Div().W(el.Dp(min(380, width-24))).MaxH(el.Dp(height-100)).ScrollY().P(18).Gap(18).Rounded(16).Bg(theme.RGB(0x1E1F23)).Border(1, theme.RGB(0x34363B)).
		TextColor(colOnChrome).Shadow(theme.ElevationLg).Child(el.Text("Display").TextSize(16).Bold())
	panel.Child(s.choices("Quality", [][2]string{{connection.QualityAuto, "Auto"}, {connection.QualitySmooth, "Fast"}, {connection.QualityClear, "Lossless"}}, s.conn.Quality, s.changeQuality),
		el.Text("Changing quality reconnects the session. Auto uses high-performance streaming when available. Fast reduces color depth; Lossless preserves image detail.").TextSize(12).TextColor(colChromeDim).LineHeight(1.5),
	)
	if s.client != nil && s.conn.Proto == connection.ProtocolMac {
		sw := kit.Switch("", s.serverScale).Color(colOnline).FocusRing(false).OnChange(func(on bool) {
			s.serverScale = on
			f := 1.0
			if on {
				f = 0.5
			}
			if c := s.client; c != nil {
				go func() {
					if err := c.SetServerScale(f); err != nil {
						s.report("Couldn't change remote scaling: " + err.Error())
						core.Update(func() { s.serverScale = !on })
					}
				}()
			}
		})
		panel.Child(el.Div().Row().Gap(12).Child(
			el.Div().Grow().Gap(2).Child(
				el.Text("Stream at half resolution").TextSize(14).Medium(),
				el.Text("Your Mac sends a smaller image to reduce bandwidth and improve responsiveness.").TextSize(12).TextColor(colChromeDim).LineHeight(1.4),
			),
			sw.Render(cx),
		))
	}
	if s.notice != "" {
		panel.Child(el.Text(s.notice).TextSize(12).TextColor(colChromeDim))
	}
	if l := s.layout; l != nil && len(l.Displays) > 1 {
		chips := el.Div().Row().Wrap().Gap(8)
		chip := func(id uint32, name string) {
			on := l.Current == id
			b := control().ID(fmt.Sprint("disp-", id)).H(el.Dp(40)).Px(12).Rounded(10).Center().CursorPointer().
				Border(1, theme.RGB(0x3A3D44)).Name(name).Selected(on).
				OnClick(func() {
					if c := s.client; c != nil {
						go func() {
							if err := c.SelectDisplay(id); err != nil {
								s.report("Couldn't switch displays: " + err.Error())
							}
						}()
					}
				}).Child(el.Text(name).TextSize(13))
			if on {
				b.Bg(theme.RGB(0x3A3D44))
			}
			chips.Child(b)
		}
		for i, d := range l.Displays {
			name := fmt.Sprintf("Display %d", i+1)
			if d.Main {
				name = "Main Display"
			}
			chip(d.ID, name)
		}
		chip(rfb.AllDisplays, "All Displays")
		panel.Child(el.Div().Gap(8).Child(label("Remote Displays"), chips))
	}
	return panel
}

func (s *sessionView) refresh() {
	s.panel = ""
	if s.screen.keyboard {
		s.screen.focusKeyboard()
	}
	if c := s.client; c != nil {
		go func() {
			if err := c.Refresh(); err != nil {
				s.report("Couldn't refresh the screen: " + err.Error())
			}
		}()
	}
}

// keyBar is the row of keys a touch keyboard lacks. Modifiers latch until
// the next key.
func (s *sessionView) keyBar(cx *el.Context) el.Element {
	keys := el.Div().Row().H(el.Dp(58)).Gap(6)
	mac := s.conn.Proto == connection.ProtocolMac
	key := func(id, label string, sym uint32, mod bool) {
		latched := mod && s.screen.latched(sym)
		bg, fg, border := colChromeKey, colOnChrome, theme.RGB(0x34363B)
		if latched {
			bg, fg, border = theme.RGB(0xE9EEF8), theme.RGB(0x14305E), theme.RGB(0xE9EEF8)
		}
		var face el.Element = el.Text(label).TextSize(14).Medium()
		if mac {
			// iOS's portable font fallback lacks these modifier glyphs.
			// Draw their shapes directly, rather than showing missing-glyph boxes.
			switch sym {
			case rfb.XKControlL:
				face = icon(cx, "key-control", 22, fg)
			case rfb.XKAltL:
				face = icon(cx, "key-option", 22, fg)
			}
		}
		keys.Child(el.Div().ID(id).Focusable(false).NoShrink().MinW(el.Dp(48)).H(el.Dp(44)).Px(10).Rounded(9).Bg(bg).Border(1, border).
			TextColor(fg).Center().CursorPointer().Name(label).Selected(latched).
			OnClick(func() {
				s.screen.focusKeyboard()
				if mod {
					s.screen.toggleLatch(sym)
				} else {
					s.screen.tap(sym)
				}
			}).Child(face))
	}
	sep := func() { keys.Child(el.Div().W(el.Dp(1)).H(el.Dp(26)).Mx(4).Bg(theme.RGB(0x3A3C41))) }
	key("k-esc", "esc", rfb.XKEscape, false)
	key("k-tab", "tab", rfb.XKTab, false)
	sep()
	if mac {
		key("k-ctrl", "Control", rfb.XKControlL, true)
		key("k-alt", "Option", rfb.XKAltL, true)
		key("k-cmd", "⌘", rfb.XKSuperL, true)
		key("k-shift", "⇧", rfb.XKShiftL, true)
	} else {
		key("k-ctrl", "Ctrl", rfb.XKControlL, true)
		key("k-alt", "Alt", rfb.XKAltL, true)
		key("k-cmd", "Super", rfb.XKSuperL, true)
		key("k-shift", "Shift", rfb.XKShiftL, true)
	}
	sep()
	key("k-left", "←", rfb.XKLeft, false)
	key("k-up", "↑", rfb.XKUp, false)
	key("k-down", "↓", rfb.XKDown, false)
	key("k-right", "→", rfb.XKRight, false)
	sep()
	keys.Child(el.Div().ID("k-fn").Focusable(false).NoShrink().MinW(el.Dp(48)).H(el.Dp(44)).Rounded(9).Bg(colChromeKey).Center().CursorPointer().Name("Function keys").Selected(s.showFn).OnClick(func() { s.screen.focusKeyboard(); s.showFn = !s.showFn }).Child(el.Text("fn").TextSize(14)))
	// Only the keys scroll. Keep the single collapse control reachable even
	// in a narrow viewport or after the function-key row is expanded.
	bar := el.Div().Row().H(el.Dp(58)).Px(10).Gap(6).Bg(colChrome).Border(1, theme.RGB(0x2E3034)).Child(
		el.Div().Grow().ScrollX().Child(keys),
		control().ID("k-hide").NoShrink().Size(el.Dp(48)).Rounded(12).Bg(colChromeKey).Center().CursorPointer().Name("Hide keyboard").
			OnClick(func() { s.screen.setKeyboard(false) }).Child(icon(cx, "hidekbd", 24, colOnChrome)),
	)
	column := el.Div()
	if s.showFn {
		functions := el.Div().Row().Gap(6).P(10).Bg(colChrome)
		for index := range 12 {
			functions.Child(el.Div().ID(fmt.Sprint("function-", index)).Focusable(false).NoShrink().MinW(el.Dp(48)).H(el.Dp(44)).Rounded(9).Bg(colChromeKey).Center().CursorPointer().Name(fmt.Sprint("F", index+1)).OnClick(func() { s.screen.focusKeyboard(); s.screen.tap(rfb.XKF1 + uint32(index)) }).Child(el.Text(fmt.Sprint("F", index+1)).TextSize(14)))
		}
		column.Child(el.Div().ScrollX().Child(functions))
	}
	return column.Child(bar)
}

// hintVisible shows the gesture hint for the first seconds of a session on
// a touch device.
func (s *sessionView) hintVisible() bool {
	return runtime.GOOS == "ios" && time.Since(s.started) < 6*time.Second
}

func (s *sessionView) hint() el.Element {
	title, items := "Trackpad mode", [][2]string{{"Swipe", "Move pointer"}, {"Tap", "Click"}, {"Two-finger tap", "Right-click"}, {"Two-finger swipe", "Scroll"}, {"Tap, then hold", "Drag"}}
	if s.screen.mode == modeTouch {
		title, items = "Touch mode", [][2]string{{"Tap", "Click where you touch"}, {"Touch and hold", "Right-click"}, {"Pinch", "Zoom"}, {"Two-finger swipe", "Pan or scroll"}}
	}
	row := el.Div().Row().Wrap().Gap(14).Px(18).Py(10).Rounded(14).Bg(colChrome).Border(1, theme.RGB(0x2E3034)).
		Child(el.Text(title).TextSize(13).Bold())
	for _, it := range items {
		row.Child(el.Div().Row().Gap(4).Child(el.Text(it[0]).TextSize(13).Medium(), el.Text(it[1]).TextSize(13).TextColor(colChromeDim)))
	}
	return row
}

func (s *sessionView) report(message string) {
	core.Update(func() {
		if s.a.sess == s {
			s.notice = message
		}
	})
}

func (s *sessionView) changeQuality(quality string) {
	if quality == s.conn.Quality || s.next != nil || s.client == nil {
		return
	}
	profile := s.conn
	if saved, ok := s.a.store.Get(profile.ID); ok {
		profile = saved
	}
	profile.Quality = quality
	var err error
	profile, err = s.a.store.Put(profile)
	if err != nil {
		s.notice = "Couldn't save your quality preference: " + err.Error()
		return
	}
	s.next = &profile
	s.notice = "Reconnecting with new quality settings…"
	go s.client.Close()
}
