package ui

import (
	"fmt"
	"image"
	"image/color"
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
	rateBytes  int64
	rateAt     time.Time
	rate       float64
	bitrate    float64 // actual incoming bit/s, not the configured ceiling

	panel       string // "", "input", "display", "zoom"
	showInfo    bool
	media       rfb.MediaDiagnostics
	serverScale bool
	// scaleSwitch lives as long as the session: a switch's identity is
	// its pointer, and a new one each frame never completes a tap.
	scaleSwitch    *kit.SwitchView
	scaleRemote    func(float64) error // tests; nil sends to the client
	hideBar        bool
	autoHideBar    bool
	chromeSpace    f32.Point
	barPosition    f32.Point // horizontal centre and top edge, in dp
	barEdge        toolbarEdge
	barPlaced      bool
	barDrag        toolbarDrag
	showFn         bool
	showNumbers    bool
	showSymbols    bool
	password       string
	next           *connection.Profile
	notice         string
	introDismissed bool
	showHelp       bool
	// The RDP desktop follows the view; resizes settle before one is sent.
	resizeTimer *time.Timer
	resizeTo    image.Point
	reconnect   int // this connection's reconnect attempt; 0 for a fresh one
}

const remoteResizeDelay = 400 * time.Millisecond

// remoteCanvas runs under the frame lock when the view's canvas changes.
func (s *sessionView) remoteCanvas(size image.Point) {
	s.resizeTo = size
	if s.resizeTimer != nil {
		s.resizeTimer.Stop()
	}
	s.resizeTimer = time.AfterFunc(remoteResizeDelay, func() { core.Update(s.resizeRemote) })
}

func (s *sessionView) resizeRemote() {
	if s.a.sess != s || s.client == nil {
		return
	}
	client, size, scale := s.client, s.resizeTo, s.a.pxPerDp
	go client.Resize(size, scale) // a busy socket must not stall the UI
}

func (s *sessionView) Render(cx *el.Context) el.Element {
	s.updateChromeLayout(cx)
	s.screen.keyboardInset = 0
	s.screen.keyboardTopInset = 0
	bar := s.toolbarGeometry(cx)
	if !bar.collapsed && bar.at.Y <= 56 {
		s.screen.keyboardTopInset = int((bar.at.Y + bar.size.Y + 12) * cx.PixelScale())
	}
	if s.screen.keyboard {
		inset := s.keyBarHeight() + 12 // extension rows and a little caret clearance
		s.screen.keyboardInset = int(inset * cx.PixelScale())
	}
	root := el.Div().Grow().Bg(color.NRGBA{A: 255}).TextColor(colOnChrome)
	if s.connecting {
		label := "Connecting to " + s.conn.Title() + "…"
		if s.reconnect > 0 {
			label = "Reconnecting to " + s.conn.Title() + "…"
		}
		return root.Center().Gap(16).Child(
			kit.Spinner().Render(cx),
			el.Text(label).TextSize(15),
			control().ID("cancel-connect").Px(18).H(el.Dp(40)).Rounded(10).Bg(colChromeKey).Center().CursorPointer().
				Name("Cancel").OnClick(s.a.disconnect).Child(el.Text("Cancel").TextSize(15)),
		)
	}
	s.sampleRates(cx.Now())
	root.Child(el.Widget(s.screen).Grow())
	if b := s.selectionBubble(cx); b != nil {
		root.Child(b)
	}
	root.Child(s.connectionInfo(cx, bar))
	root.Child(s.floatingToolbar(cx, bar))
	if s.showHelp {
		root.Child(s.sessionHelp(cx))
	} else if s.introVisible(cx.Now()) {
		cx.After(s, 8*time.Second, func() { s.introDismissed = true })
		root.Child(s.connectionIntro(cx))
	}
	if s.screen.keyboard {
		root.Child(el.Div().Absolute().Bottom(0).Left(0).Right(0).Child(s.keyBar(cx)))
	} else {
		root.Child(s.keyboardButton(cx))
	}
	if s.notice != "" {
		width, _ := cx.ViewportSize()
		root.Child(el.Div().Absolute().Top(80).Left(0).Right(0).Row().Justify(el.Center).Child(
			el.Div().Row().MaxW(el.Dp(width-24)).P(12).Gap(12).Rounded(10).Bg(colChrome).Child(el.Text(s.notice).TextSize(13), control().Size(el.Dp(24)).Center().CursorPointer().Name("Dismiss session message").OnClick(func() { s.notice = "" }).Child(icon(cx, "close", 14, colOnChrome))),
		))
	}
	placement := el.Bottom
	switch s.barEdge {
	case toolbarLeft:
		placement = el.Right
	case toolbarRight:
		placement = el.Left
	case toolbarBottom:
		placement = el.Top
	}
	switch s.panel {
	case "display":
		cx.Overlay("display", el.Anchored("tb-display", s.displayPanel(cx)).Placement(placement, el.Center).
			Offset(10).OnDismiss(func() { s.panel = "" }))
	case "input":
		cx.Overlay("input", el.Anchored("tb-input", s.inputPanel(cx)).Placement(placement, el.Center).
			Offset(10).OnDismiss(func() { s.panel = "" }))
	case "zoom":
		cx.Overlay("zoom", el.Anchored("tb-zoom", s.zoomPanel(cx)).Placement(placement, el.Center).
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
	hideIcon := "hide-toolbar"
	switch s.barEdge {
	case toolbarRight:
		hideIcon = "hide-toolbar-right"
	case toolbarLeft:
		hideIcon = "hide-toolbar-left"
	case toolbarBottom:
		hideIcon = "hide-toolbar-bottom"
	}
	bar := el.Div().ID("session-toolbar").Name("Session toolbar").W(el.Dp(box.size.X)).H(el.Dp(box.size.Y)).P(6).Gap(2).Rounded(16).Bg(colChrome).Border(1, theme.RGB(0x2E3034)).Shadow(theme.ElevationLg)
	grip := control().ID("tb-drag").Name("Move toolbar").Size(el.Dp(44)).NoShrink().Rounded(11).Center().Cursor(pointer.CursorGrab).
		DragAccept(acceptToolbarDrag).OnDrag(s.dragToolbar(cx, box)).Child(el.Div().Disabled(true).Child(icon(cx, "grip", 22, colChromeDim)))
	actions := []el.Element{
		s.tool(cx, "tb-input", "Input mode", modeIcon, s.panel == "input", func() { s.toggle("input") }),
		s.tool(cx, "tb-display", "Display settings", "monitor", s.panel == "display", func() { s.toggle("display") }),
		s.tool(cx, "tb-zoom", "Zoom", "zoom", s.panel == "zoom", func() { s.toggle("zoom") }),
		s.tool(cx, "tb-refresh", "Refresh screen", "refresh", false, s.refresh),
		s.tool(cx, "tb-close", "Disconnect", "disconnect", false, s.a.disconnect),
	}
	hide := s.tool(cx, "tb-hide", "Hide toolbar", hideIcon, false, func() { s.setToolbarHidden(true) })
	if box.scroll {
		return bar.Row().Child(grip, el.Div().Grow().ScrollX().Child(el.Div().Row().Gap(2).Child(actions...)), hide)
	}
	return bar.Grid(box.columns).Child(grip).Child(actions...).Child(hide)
}

func (s *sessionView) toggle(p string) {
	s.introDismissed = true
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
	panel := el.Div().Name("Display settings panel").W(el.Dp(min(380, width-24))).MaxH(el.Dp(height-100)).ScrollY().P(18).Gap(18).Rounded(16).Bg(theme.RGB(0x1E1F23)).Border(1, theme.RGB(0x34363B)).
		TextColor(colOnChrome).Shadow(theme.ElevationLg).Child(el.Text("Display").TextSize(16).Bold())
	if s.conn.Proto == connection.ProtocolRDP {
		panel.Child(rdpScalePicker("session-rdp-scale-", s.conn.RDPScale, true, s.next != nil, s.changeRDPScale))
	}
	panel.Child(s.choices("Quality", [][2]string{{connection.QualityAuto, "Auto"}, {connection.QualitySmooth, "Fast"}, {connection.QualityClear, "Lossless"}}, s.conn.Quality, s.changeQuality),
		el.Text("Changing quality reconnects the session. Auto uses high-performance streaming when available. Fast reduces color depth; Lossless preserves image detail.").TextSize(12).TextColor(colChromeDim).LineHeight(1.5),
	)
	if s.conn.Proto == connection.ProtocolMac && s.conn.Quality == connection.QualityAuto {
		panel.Child(videoPresetPicker("session-video-", s.conn.VideoPreset, true, s.next != nil, s.changeVideoPreset))
	}
	if s.client != nil && s.conn.Proto == connection.ProtocolMac {
		if s.scaleSwitch == nil {
			s.scaleSwitch = kit.Switch("", s.serverScale).Color(colOnline).FocusRing(false)
		}
		sw := s.scaleSwitch
		sw.SetValue(s.serverScale)
		sw.OnChange(func(on bool) {
			s.serverScale = on
			f := 1.0
			if on {
				f = 0.5
			}
			scale := s.scaleRemote
			if scale == nil && s.client != nil {
				scale = s.client.SetServerScale
			}
			if scale != nil {
				go func() {
					if err := scale(f); err != nil {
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

func (s *sessionView) report(message string) {
	core.Update(func() {
		if s.a.sess == s {
			s.notice = message
		}
	})
}

func (s *sessionView) changeQuality(quality string) {
	if quality == s.conn.Quality {
		return
	}
	s.changeDisplayPreferences(func(profile *connection.Profile) { profile.Quality = quality })
}

func (s *sessionView) changeVideoPreset(preset string) {
	if preset == s.conn.VideoPresetKey() {
		return
	}
	s.changeDisplayPreferences(func(profile *connection.Profile) { profile.VideoPreset = preset })
}

func (s *sessionView) changeDisplayPreferences(change func(*connection.Profile)) {
	if s.next != nil || s.client == nil {
		return
	}
	profile := s.conn
	if saved, ok := s.a.store.Get(profile.ID); ok {
		profile = saved
	}
	change(&profile)
	var err error
	profile, err = s.a.store.Put(profile)
	if err != nil {
		s.notice = "Couldn't save your display preference: " + err.Error()
		return
	}
	s.next = &profile
	s.notice = "Reconnecting with new display settings…"
	go s.client.Close()
}
