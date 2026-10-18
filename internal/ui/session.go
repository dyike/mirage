package ui

import (
	"fmt"
	"image"
	"image/color"
	"runtime"
	"time"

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

	panel       string // "", "display", "more"
	serverScale bool
	hideBar     bool
	showFn      bool
	password    string
	next        *connection.Profile
	notice      string
}

func (s *sessionView) Render(cx *el.Context) el.Element {
	s.screen.keyboardInset = 0
	s.screen.keyboardTopInset = 0
	if !s.hideBar {
		s.screen.keyboardTopInset = int(80 * cx.PixelScale())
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
			el.Div().ID("cancel-connect").Px(18).H(el.Dp(40)).Rounded(10).Bg(colChromeKey).Center().CursorPointer().
				Name("Cancel").OnClick(s.a.disconnect).Child(el.Text("Cancel").TextSize(15)),
		)
	}
	if now := time.Now(); now.Sub(s.rateAt) >= time.Second {
		n := s.screen.stats()
		s.rate = float64(n-s.rateFrames) / now.Sub(s.rateAt).Seconds()
		s.rateFrames, s.rateAt = n, now
	}
	root.Child(el.Widget(s.screen).Grow())
	if s.hideBar {
		root.Child(el.Div().Absolute().Top(6).Left(0).Right(0).Row().Justify(el.Center).Child(
			el.Div().ID("show-bar").W(el.Dp(64)).H(el.Dp(20)).Center().CursorPointer().Name("Show toolbar").
				OnClick(func() { s.hideBar = false }).
				Child(el.Div().W(el.Dp(40)).H(el.Dp(5)).Rounded(3).Bg(theme.RGB(0x8A8D93)))))
	} else {
		root.Child(el.Div().Absolute().Top(12).Left(0).Right(0).Row().Justify(el.Center).Child(s.toolbar(cx)))
	}
	if s.screen.keyboard {
		root.Child(el.Div().Absolute().Bottom(0).Left(0).Right(0).Child(s.keyBar(cx)))
	} else if s.hintVisible() {
		root.Child(el.Div().Absolute().Bottom(28).Left(0).Right(0).Row().Justify(el.Center).Child(s.hint()))
	}
	if s.notice != "" {
		width, _ := cx.ViewportSize()
		root.Child(el.Div().Absolute().Top(80).Left(0).Right(0).Row().Justify(el.Center).Child(
			el.Div().Row().MaxW(el.Dp(width-24)).P(12).Gap(12).Rounded(10).Bg(colChrome).Child(el.Text(s.notice).TextSize(13), el.Div().Size(el.Dp(24)).Center().CursorPointer().Name("Dismiss session message").OnClick(func() { s.notice = "" }).Child(icon(cx, "close", 14, colOnChrome))),
		))
	}
	switch s.panel {
	case "display":
		cx.Overlay("display", el.Anchored("tb-display", s.displayPanel(cx)).Placement(el.Bottom, el.Center).
			Offset(10).OnDismiss(func() { s.panel = "" }))
	case "more":
		cx.Overlay("more", el.Anchored("tb-more", s.moreMenu()).Placement(el.Bottom, el.End).
			Offset(10).OnDismiss(func() { s.panel = "" }))
	}
	return root
}

// tool is a 44 dp toolbar button.
func (s *sessionView) tool(cx *el.Context, id, name, ic string, on bool, fn func()) el.Element {
	b := el.Div().ID(id).Size(el.Dp(44)).Rounded(11).Center().CursorPointer().Name(name).Selected(on).OnClick(fn).
		Child(icon(cx, ic, 22, colOnChrome))
	if on {
		b.Bg(colChromeHi)
	}
	return b
}

func (s *sessionView) toolbar(cx *el.Context) el.Element {
	divider := func() el.Element { return el.Div().W(el.Dp(1)).H(el.Dp(26)).Mx(6).Bg(theme.RGB(0x3A3C41)) }
	stats := fmt.Sprintf("%d×%d · %.0f fps", s.size.X, s.size.Y, s.rate)
	trackpad := s.screen.mode == modeTrackpad
	bar := el.Div().Row().H(el.Dp(56)).Px(6).Gap(2).Rounded(16).Bg(colChrome).Border(1, theme.RGB(0x2E3034)).Shadow(theme.ElevationLg).Child(
		s.tool(cx, "tb-close", "Disconnect", "close", false, s.a.disconnect),
	)
	width, _ := cx.ViewportSize()
	if width >= 620 {
		bar.Child(divider(), el.Div().Px(8).W(el.Dp(180)).Gap(1).Child(
			el.Text(s.conn.Title()).TextSize(14).Medium().MaxLines(1),
			el.Div().Row().Gap(5).Child(
				el.Div().Size(el.Dp(6)).Rounded(3).Bg(theme.RGB(0x4CC27A)),
				el.Text(stats).TextSize(11).Mono().TextColor(colChromeDim),
			),
		), divider())
	}
	return bar.Child(
		s.tool(cx, "tb-keyboard", "Keyboard", "keyboard", s.screen.keyboard, func() { s.panel = ""; s.screen.setKeyboard(!s.screen.keyboard) }),
		el.Div().Row().P(2).Mx(4).Rounded(11).Bg(theme.RGB(0x26282C)).Child(
			s.tool(cx, "tb-trackpad", "Trackpad mode", "trackpad", trackpad, func() { s.screen.setMode(modeTrackpad) }),
			s.tool(cx, "tb-touch", "Touch mode", "hand", !trackpad, func() { s.screen.setMode(modeTouch) }),
		),
		s.tool(cx, "tb-display", "Display settings", "monitor", s.panel == "display", func() { s.toggle("display") }),
		s.tool(cx, "tb-more", "More options", "more", s.panel == "more", func() { s.toggle("more") }),
	)
}

func (s *sessionView) toggle(p string) {
	if s.panel == p {
		s.panel = ""
	} else {
		if s.screen.keyboard {
			s.screen.setKeyboard(false)
		}
		s.panel = p
	}
}

func (s *sessionView) displayPanel(cx *el.Context) el.Element {
	label := func(t string) el.Element { return el.Text(t).TextSize(12).TextColor(colChromeDim) }
	width, height := cx.ViewportSize()
	panel := el.Div().W(el.Dp(min(380, width-24))).MaxH(el.Dp(height-100)).ScrollY().P(18).Gap(18).Rounded(16).Bg(theme.RGB(0x1E1F23)).Border(1, theme.RGB(0x34363B)).
		TextColor(colOnChrome).Shadow(theme.ElevationLg).Child(el.Text("Display").TextSize(16).Bold())
	choices := func(title string, options [][2]string, selected string, change func(string)) el.Element {
		row := el.Div().Grid(len(options)).Gap(3).P(3).Rounded(10).Bg(colChromeKey)
		for _, option := range options {
			button := el.Div().ID("display-" + title + "-" + option[0]).H(el.Dp(38)).Rounded(8).Center().CursorPointer().Name(option[1]).Selected(selected == option[0]).Disabled(s.next != nil).OnClick(func() { change(option[0]) }).Child(el.Text(option[1]).TextSize(14))
			if selected == option[0] {
				button.Bg(colChromeHi)
			}
			row.Child(button)
		}
		return el.Div().Gap(8).Child(label(title), row)
	}
	panel.Child(choices("Quality", [][2]string{{connection.QualityAuto, "Auto"}, {connection.QualitySmooth, "Fast"}, {connection.QualityClear, "Lossless"}}, s.conn.Quality, s.changeQuality),
		el.Text("Changing quality reconnects the session. Auto uses high-performance streaming when available. Fast reduces color depth; Lossless preserves image detail.").TextSize(12).TextColor(colChromeDim).LineHeight(1.5),
		choices("Scaling", [][2]string{{"0", "Fit"}, {"1", "Fill"}, {"2", "Actual Size"}}, fmt.Sprint(s.screen.viewMode), func(value string) {
			mode := displayFit
			if value == "1" {
				mode = displayFill
			}
			if value == "2" {
				mode = displayPixels
			}
			s.screen.setDisplayMode(mode)
		}),
	)
	if s.client != nil && s.conn.Proto == connection.ProtocolMac {
		sw := kit.Switch("", s.serverScale).Color(colOnline).OnChange(func(on bool) {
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
			b := el.Div().ID(fmt.Sprint("disp-", id)).H(el.Dp(40)).Px(12).Rounded(10).Center().CursorPointer().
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
				b.Bg(theme.RGB(0x3A3D44)).Border(1, theme.RGB(0x8DB8FF))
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
	mode := "RFB"
	if s.screen.video {
		mode = "High Performance (HEVC)"
	}
	return panel.Child(el.Div().Gap(4).Pt(4).Child(
		el.Div().H(el.Dp(1)).Bg(theme.RGB(0x2E3034)),
		el.Text(fmt.Sprintf("%d×%d · %s · %.0f fps", s.size.X, s.size.Y, mode, s.rate)).TextSize(11).Mono().TextColor(colChromeDim).Pt(8),
	))
}

func (s *sessionView) moreMenu() el.Element {
	row := func(id, label string, fn func()) el.Element {
		return el.Div().ID(id).H(el.Dp(44)).Px(16).Row().CursorPointer().Name(label).
			Hover(func(st *el.Style) { st.Bg(theme.RGB(0x2A2C30)) }).
			OnClick(func() { s.panel = ""; fn() }).Child(el.Text(label).TextSize(15))
	}
	return el.Div().W(el.Dp(220)).Py(6).Rounded(12).Bg(theme.RGB(0x1E1F23)).Border(1, theme.RGB(0x34363B)).
		TextColor(colOnChrome).Shadow(theme.ElevationLg).Child(
		row("more-refresh", "Refresh Screen", func() {
			if c := s.client; c != nil {
				go func() {
					if err := c.Refresh(); err != nil {
						s.report("Couldn't refresh the screen: " + err.Error())
					}
				}()
			}
		}),
		row("more-hide", "Hide Toolbar", func() { s.hideBar = true }),
		row("more-disconnect", "Disconnect", s.a.disconnect),
	)
}

// keyBar is the row of keys a touch keyboard lacks. Modifiers latch until
// the next key.
func (s *sessionView) keyBar(cx *el.Context) el.Element {
	bar := el.Div().Row().H(el.Dp(58)).Px(10).Gap(6).Bg(colChrome).Border(1, theme.RGB(0x2E3034))
	key := func(id, label string, sym uint32, mod bool) {
		latched := mod && s.screen.latched(sym)
		bg, fg, border := colChromeKey, colOnChrome, theme.RGB(0x34363B)
		if latched {
			bg, fg, border = theme.RGB(0xE9EEF8), theme.RGB(0x14305E), theme.RGB(0xE9EEF8)
		}
		bar.Child(el.Div().ID(id).Focusable(false).NoShrink().MinW(el.Dp(48)).H(el.Dp(44)).Px(10).Rounded(9).Bg(bg).Border(1, border).
			TextColor(fg).Center().CursorPointer().Name(label).Selected(latched).
			OnClick(func() {
				s.screen.focusKeyboard()
				if mod {
					s.screen.toggleLatch(sym)
				} else {
					s.screen.tap(sym)
				}
			}).Child(el.Text(label).TextSize(14).Medium()))
	}
	sep := func() { bar.Child(el.Div().W(el.Dp(1)).H(el.Dp(26)).Mx(4).Bg(theme.RGB(0x3A3C41))) }
	mac := s.conn.Proto == connection.ProtocolMac
	key("k-esc", "esc", rfb.XKEscape, false)
	key("k-tab", "tab", rfb.XKTab, false)
	sep()
	if mac {
		key("k-ctrl", "⌃", rfb.XKControlL, true)
		key("k-alt", "⌥", rfb.XKAltL, true)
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
	bar.Child(el.Div().ID("k-fn").Focusable(false).NoShrink().MinW(el.Dp(48)).H(el.Dp(44)).Rounded(9).Bg(colChromeKey).Center().CursorPointer().Name("Function keys").Selected(s.showFn).OnClick(func() { s.screen.focusKeyboard(); s.showFn = !s.showFn }).Child(el.Text("fn").TextSize(14)))
	bar.Child(el.Div().Grow())
	bar.Child(el.Div().ID("k-hide").NoShrink().Size(el.Dp(44)).Center().CursorPointer().Name("Hide keyboard").
		OnClick(func() { s.screen.setKeyboard(false) }).Child(icon(cx, "hidekbd", 22, colOnChrome)))
	column := el.Div()
	if s.showFn {
		functions := el.Div().Row().Gap(6).P(10).Bg(colChrome)
		for index := range 12 {
			functions.Child(el.Div().ID(fmt.Sprint("function-", index)).Focusable(false).NoShrink().MinW(el.Dp(48)).H(el.Dp(44)).Rounded(9).Bg(colChromeKey).Center().CursorPointer().Name(fmt.Sprint("F", index+1)).OnClick(func() { s.screen.focusKeyboard(); s.screen.tap(rfb.XKF1 + uint32(index)) }).Child(el.Text(fmt.Sprint("F", index+1)).TextSize(14)))
		}
		column.Child(el.Div().ScrollX().Child(functions))
	}
	return column.Child(el.Div().ScrollX().Child(bar))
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
