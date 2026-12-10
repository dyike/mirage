package ui

import (
	"fmt"
	"image"
	"image/color"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/motion"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
	"github.com/dyike/mirage/internal/session"
)

// session is one open connection: the remote screen, full bleed, with a
// floating toolbar, its panels and the special-key bar.
type sessionView struct {
	micPoll                bool
	sshTitle, sshDirectory string
	sshMetadataAt          time.Time
	sshMetadataBusy        bool
	sshTabID               uint64
	sshEnded               string
	sshIdentity            *rdpCertificatePrompt
	imagePreview           *terminalImagePreview
	a                      *App
	conn                   connection.Profile
	client                 *session.Client
	terminal               *session.Terminal
	terminalView           *terminalView
	screen                 *screen
	cancel                 func()

	connecting      bool
	name            string
	size            image.Point
	layout          *rfb.DisplayLayout
	desktop         *rfb.DesktopLayout
	displayID       uint32
	displaySelected bool
	started         time.Time

	rateFrames  int
	rateBytes   int64
	rateAt      time.Time
	rate        float64
	bitrate     float64 // actual incoming bit/s, not the configured ceiling
	infoStats   session.ConnectionStats
	infoLatency string // sampled with infoStats, never on every video redraw
	infoAt      time.Time
	infoClient  *session.Client
	inputRate   float64 // complete video access units accepted by the decoder / s
	inputKnown  bool

	clipboardFocused bool
	resumeChecking   bool
	resumeGeneration uint64
	ended            chan struct{}

	panel           string // "", "input", "display", "zoom"
	inputSwitchEdit inputSwitchEditor
	showInfo        bool
	media           rfb.MediaDiagnostics
	serverScale     bool
	// scaleSwitch lives as long as the session: a switch's identity is
	// its pointer, and a new one each frame never completes a tap.
	scaleSwitch       *kit.SwitchView
	swapAltSwitch     *kit.SwitchView
	scaleRemote       func(float64) error // tests; nil sends to the client
	hideBar               bool
	topChromeVisibleUntil time.Time
	topChromeRev          uint64
	topChromeInit         bool
	sidebarCollapsed      bool
	sidebarMotion     motion.Value
	autoHideBar       bool
	chromeSpace       f32.Point
	barPosition       f32.Point // horizontal centre and top edge, in dp
	barEdge           toolbarEdge
	barPlaced         bool
	barDrag           toolbarDrag
	kbdFab            floatingFabState
	micFab            floatingFabState
	showFn            bool
	showNumbers       bool
	showSymbols       bool
	showMore          bool
	showShortcuts     bool
	keyboardCollapsed bool
	dockViewport      f32.Point // viewport before the IME reduces the available height
	showExtra         bool
	dockPressedID     string
	dockPressPos      f32.Point
	dockRepeatedID    string
	dockRepeatAt      time.Time
	dockPressTags     map[string]*byte
	password          string
	next              *connection.Profile
	notice            string
	noticeAutoHide    bool
	noticeRevision    uint64
	copied            string // copy control currently showing feedback
	copyRevision      uint64
	introDismissed    bool
	showHelp          bool
	desktopKeys       bool
	// Adaptive desktops follow the view; resizes settle before one is sent.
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
	go func() { // a busy socket must not stall the UI
		if err := client.Resize(size, scale); err != nil {
			s.report("Couldn't adapt the remote resolution: " + err.Error())
		}
	}()
}

func (s *sessionView) Render(cx *el.Context) el.Element {
	if s.conn.Proto == connection.ProtocolSSH && s.sshEnded != "" && s.terminalView == nil {
		return s.sshFailureView()
	}
	if s.terminalView != nil {
		return s.sshSession(cx)
	}
	if !s.a.desktop {
		s.updateChromeLayout(cx)
	}
	s.screen.keyboardInset = 0
	s.screen.keyboardTopInset = 0
	bar := s.toolbarGeometry(cx)
	if !bar.collapsed && bar.at.Y <= 56 {
		s.screen.keyboardTopInset = int((bar.at.Y + bar.size.Y + 12) * cx.PixelScale())
	}
	if s.keyBarVisible() && s.screen.keyboard {
		inset := s.keyboardDockHeight(cx) + 12 // extension rows and a little caret clearance
		s.screen.keyboardInset = int(inset * cx.PixelScale())
	}
	root := el.Div().Grow().Bg(color.NRGBA{A: 255}).TextColor(colOnChrome)
	if s.connecting {
		if s.a.desktop && !s.a.titleNavigation {
			root.Child(el.Div().Absolute().Top(4).Left(8).Child(s.desktopNavigation(cx)))
		}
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
	if s.screen.clipboard && s.client != nil && s.client.Input.RichClipboard() {
		window := core.CurrentWindow()
		cx.Poll(&s.screen.clipboard, 750*time.Millisecond, func() bool {
			focused := s.screen.focused && (window == nil || window.Focused())
			if focused && !s.clipboardFocused {
				s.client.Input.SyncClipboard()
			}
			s.clipboardFocused = focused
			return false
		})
	} else {
		s.clipboardFocused = false
	}
	if s.a.desktop {
		s.screen.swapAltCommand = s.conn.Proto == connection.ProtocolMac && s.a.store.PreferencesSnapshot().SwapAltCommand
		s.screen.keyboardInset, s.screen.keyboardTopInset = 0, 0
		return s.desktopSession(cx)
	}
	if s.a.inPiP() {
		return root.Child(el.Widget(s.screen).Grow())
	}
	canvas := el.Div().Name("Remote desktop canvas").Grow().
		Pt(s.a.safeTop).Pb(s.a.safeBottom).Pl(s.a.safeLeft).Pr(s.a.safeRight).
		Child(el.Widget(s.screen).Grow())
	root.Child(canvas)
	s.microphoneControl(cx, root)
	if b := s.selectionBubble(cx); b != nil {
		root.Child(b)
	}
	// Some landscape IMEs leave less than one touch target above the dock.
	// Keep the keyboard's hide control reachable; restore floating chrome as
	// soon as the viewport can contain it without covering the key rows.
	// On mobile, when the Control Center is expanded (!bar.collapsed), it hosts
	// Display, Input Keys, Connection Info, and Gestures in-place without
	// spawning overlapping legacy popups.
	inlineControlCenter := !s.a.desktop && !bar.collapsed
	if s.toolbarSpace(cx).Y >= toolbarThickness {
		if !inlineControlCenter {
			if info := s.connectionInfo(cx, bar); info != nil {
				root.Child(info)
			}
		}
		root.Child(s.floatingToolbar(cx, bar))
	}
	if s.showHelp && !inlineControlCenter {
		root.Child(s.sessionHelp(cx, bar))
	} else if !s.showHelp && !inlineControlCenter {
		if space := s.toolbarSpace(cx); space.X >= 576 && space.Y >= 360 && s.introVisible(cx.Now()) {
			cx.After(s, 8*time.Second, func() { s.introDismissed = true })
			root.Child(s.connectionIntro(cx))
		}
	}
	if mic := s.microphoneLauncher(cx); mic != nil {
		root.Child(mic)
	}
	if s.keyBarVisible() {
		root.Child(s.keyboardDock(cx).Absolute().Bottom(0).Left(0).Right(0))
	} else {
		root.Child(s.keyboardButton(cx))
	}
	if notice := s.sessionNotice(cx, bar); notice != nil {
		root.Child(notice)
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
	// Anchored layers clamp to the entire root, which includes our key dock.
	// With an expanded keyboard, even a large viewport can place a panel
	// across the dock when the toolbar is near its edge. Pin panels inside
	// the usable area whenever the dock is open, as well as in tight windows.
	pinnedPanel := s.screen.keyboard || s.toolbarSpace(cx).X < 480 || s.toolbarSpace(cx).Y < 300
	if pinnedPanel && s.panel != "" {
		root.Child(el.Div().ID("session-panel-anchor").Absolute().Left(12).Top(12).Size(el.Dp(0)))
	}
	showPanel := func(id string, content el.Element) {
		anchor, side, align, gap := "tb-"+id, placement, el.Center, float32(10)
		if pinnedPanel {
			anchor, side, align, gap = "session-panel-anchor", el.Bottom, el.Start, 0
		}
		cx.Overlay(id, el.Anchored(anchor, content).Placement(side, align).
			Offset(gap).OnDismiss(func() { s.panel = "" }))
	}
	if !inlineControlCenter {
		switch s.panel {
		case "display":
			showPanel("display", s.displayPanel(cx))
		case "input":
			showPanel("input", s.inputPanel(cx))
		case "zoom":
			showPanel("zoom", s.zoomPanel(cx))
		}
	}
	return root
}

// tool shares the compact size of the keyboard's extension keys.
func (s *sessionView) tool(cx *el.Context, id, name, ic string, on bool, fn func()) el.Element {
	b := control().ID(id).Size(el.Dp(sessionControlSize)).NoShrink().Rounded(sessionControlSize / 2).Center().CursorPointer().Name(name).Selected(on).
		Hover(func(style *el.Style) { style.Bg(colChromeKey) }).OnClick(fn).
		Child(icon(cx, ic, 18, colOnChrome))
	if on {
		prominentGlass(b, colAccent)
	} else {
		darkGlass(b)
	}
	return b
}

func (s *sessionView) toolbar(cx *el.Context, box toolbarBox) el.Element {
	modeIcon := "trackpad"
	if s.screen.mode == modeTouch {
		modeIcon = "hand"
	}
	bar := el.Div().ID("session-toolbar").Name("Session toolbar").W(el.Dp(box.size.X)).H(el.Dp(box.size.Y)).P(3).Rounded(12).Bg(colChrome).Border(1, theme.RGB(0x2E3034)).Shadow(theme.ElevationLg)
	grip := s.toolbarHandle(cx, box)
	actions := []el.Element{
		s.tool(cx, "tb-sessions", "Switch sessions", "sessions", false, s.a.openSessionPicker),
		s.informationButton(cx),
		s.helpButton(cx),
		s.tool(cx, "tb-input", "Input mode", modeIcon, s.panel == "input", func() { s.toggle("input") }),
		s.tool(cx, "tb-display", "Display settings", "monitor", s.panel == "display", func() { s.toggle("display") }),
		s.tool(cx, "tb-zoom", "Zoom", "zoom", s.panel == "zoom", func() { s.toggle("zoom") }),
		s.tool(cx, "tb-refresh", "Refresh screen", "refresh", false, s.refresh),
		s.tool(cx, "tb-close", "Disconnect", "disconnect", false, s.a.disconnect),
	}
	if !s.a.desktop && s.a.enterPiP != nil {
		actions = append(actions[:len(actions)-1], s.tool(cx, "tb-pip", "Picture-in-Picture", "pip", false, func() {
			s.panel, s.showInfo, s.showHelp = "", false, false
			size := s.size
			if size.X <= 0 || size.Y <= 0 {
				size = image.Pt(16, 9)
			}
			s.a.enterPiP(size.X, size.Y)
		}), actions[len(actions)-1])
	}
	if s.hasRemoteNavigation() {
		actions = actions[1 : len(actions)-1]
	}
	if box.scroll {
		return bar.Row().Child(grip, el.Div().Grow().ScrollX().Child(el.Div().Row().Child(actions...)))
	}
	return bar.Grid(box.columns).Child(grip).Child(actions...)
}

// Keep the card above the keyboard dock. In a shallow IME viewport, its
// header and one row of scrolling controls can use the top bar's space.
func (s *sessionView) controlCenterBounds(cx *el.Context) (top, bottom float32) {
	_, height := cx.ViewportSize()
	bottom = height - s.a.safeBottom - 12
	if s.keyBarVisible() {
		bottom -= s.keyboardDockHeight(cx)
	}
	top = min(max(54, s.a.safeTop+52), max(s.a.safeTop, bottom-144))
	return top, bottom
}

// mobileControlCenter renders an iOS Control-Center–style dark glass panel
// when the VNC/Mac/RDP floating 4-dot handle is expanded on mobile/iPad.
// Frequent actions (Trackpad/Touch, Zoom, Refresh) are 1-tap directly inside;
// Display, Input Keys, Connection Info, and Gestures drill down in-place with
// a clean Back button, and tapping outside dismisses the panel immediately.
func (s *sessionView) mobileControlCenter(cx *el.Context) el.Element {
	width, height := cx.ViewportSize()
	top, bottom := s.controlCenterBounds(cx)
	right := s.a.safeRight + 14
	if !s.keyBarVisible() {
		right = max(right, fabTuckedW+4)
	}
	panelW := max(0, min(328, width-right-s.a.safeLeft-8))
	short := height < 520
	maxH := max(0, bottom-top)

	closeBtn := control().ID("tb-toggle").Name("Hide toolbar").Size(el.Dp(30)).NoShrink().Rounded(15).
		Bg(color.NRGBA{R: 255, G: 255, B: 255, A: 18}).Center().CursorPointer().
		OnClick(func() { s.setToolbarHidden(true) }).
		Child(icon(cx, "close", 14, colOnChrome))

	backBtn := func() el.Element {
		return control().ID("cc-back").Name("Back to controls").Size(el.Dp(30)).NoShrink().Rounded(15).
			Bg(color.NRGBA{R: 255, G: 255, B: 255, A: 18}).Center().CursorPointer().
			OnClick(func() { s.panel, s.showInfo, s.showHelp = "", false, false }).
			Child(icon(cx, "hide-toolbar-left", 15, colOnChrome))
	}

	subpageTitle, bodyName := "", ""
	var subpageBody el.Element
	switch {
	case s.panel == "zoom":
		subpageTitle, bodyName = "Zoom", "Zoom panel"
		subpageBody = s.zoomPanel(cx)
	case s.panel == "display":
		subpageTitle, bodyName = "Display", "Display settings panel"
		subpageBody = s.displayPanel(cx)
	case s.panel == "input":
		subpageTitle, bodyName = "Input Keys", "Input mode panel"
		subpageBody = s.inputPanel(cx)
	case s.showInfo:
		subpageTitle, bodyName = "Connection Info", "Connection information"
		s.sampleConnectionStats(time.Now())
		cx.Poll(&s.bitrate, time.Second, func() bool {
			changed := s.sampleRates(time.Now())
			statsChanged := s.sampleConnectionStats(time.Now())
			return changed || statsChanged || s.conn.Proto == connection.ProtocolRDP
		})
		infoList := el.Div().ID("session-info").Gap(4)
		for _, field := range s.connectionInfoFields(s.infoStats) {
			infoList.Child(el.Div().Name(field.name).Row().Items(el.Center).Gap(8).Child(
				el.Text(field.label).TextSize(12).TextColor(colChromeDim).Grow(),
				el.Text(field.value).TextSize(12).Mono().MaxLines(1),
			))
		}
		infoList.Child(el.Div().Pt(4).Row().Justify(el.End).Child(
			s.copyButton(cx, "session-copy-info", "Copy connection information", s.connectionInfoText),
		))
		subpageBody = infoList
	case s.showHelp:
		subpageTitle, bodyName = "Gestures", "Gestures help"
		rows := [][2]string{
			{"1 finger drag", "Move pointer (Trackpad) or drag (Touch)"},
			{"1 finger tap", "Left click"},
			{"2 finger tap", "Right click"},
			{"2 finger drag", "Scroll / pan"},
			{"2 finger pinch", "Zoom in or out"},
		}
		if s.screen.onThreeFingerEdit != nil {
			rows = append(rows,
				[2]string{"3 finger drag", "Select text (Trackpad)"},
				[2]string{"3 finger pinch", "Pinch in to copy, spread out to paste"},
				[2]string{"3 finger tap", "Open the editing menu"},
			)
		}
		list := el.Div().Gap(8)
		for _, r := range rows {
			list.Child(el.Div().Px(10).Py(8).Rounded(10).Bg(color.NRGBA{R: 255, G: 255, B: 255, A: 10}).Gap(2).Child(
				el.Text(r[0]).TextSize(12.5).Medium(),
				el.Text(r[1]).TextSize(11.5).TextColor(colChromeDim),
			))
		}
		subpageBody = list
	}

	var card *el.DivEl
	if subpageBody != nil {
		subHeader := el.Div().Row().Items(el.Center).Gap(8).NoShrink().Child(
			backBtn(),
			el.Div().Grow().Center().Child(el.Text(subpageTitle).TextSize(15).Bold().MaxLines(1)),
			closeBtn,
		)
		pad, gap := float32(14), float32(12)
		if maxH < 150 {
			pad, gap = 4, 3
		}
		card = sessionPanelSurface("Session toolbar").ID("session-toolbar").W(el.Dp(panelW)).MaxH(el.Dp(maxH)).P(pad).Gap(gap)
		if short {
			// Pin the surface to the measured height so its rounded corners are
			// never clipped by the MaxH constraint; the body scrolls instead.
			card.H(el.Dp(maxH))
		}
		scrollID := "cc-scroll-" + subpageTitle
		body := el.Div().ID(scrollID).Name(bodyName).MaxH(el.Dp(max(0, maxH-2*pad-2*gap-32))).ScrollY().Scrollbars(el.ScrollbarHidden).Child(subpageBody)
		if s.panel == "input" && s.inputSwitchEdit.open {
			body.Decorate(func(gtx core.C, draw func()) {
				s.inputSwitchEdit.fieldScroll.reveal(cx, gtx, scrollID, body, []editorField{{id: "input-switch-custom-text", row: s.inputSwitchEdit.field}})
				draw()
			})
		}
		card.Child(
			subHeader,
			el.Div().H(el.Dp(0.5)).NoShrink().Bg(color.NRGBA{R: 255, G: 255, B: 255, A: 18}),
			body,
		)
	} else {
		tileBg := color.NRGBA{R: 255, G: 255, B: 255, A: 14}
		tileH, tilePx, tileRadius, tileGap := float32(52), float32(12), float32(14), float32(8)
		pad, gap := float32(14), float32(10)
		if short {
			tileH, tilePx, tileRadius, tileGap = 44, 10, 12, 6
			pad, gap = 10, 6
		}
		// With the keyboard open a phone leaves barely 200dp: shrink every row
		// so the whole panel still fits instead of relying on a nested scroll.
		if maxH < 260 {
			tileH, tilePx, tileRadius, tileGap = 38, 8, 10, 4
			pad, gap = 8, 4
		}
		tile := func(id, name, label, ic string, on bool, fn func()) el.Element {
			bg, ink := tileBg, colOnChrome
			if on {
				bg, ink = colAccent, colWhite
			}
			return control().ID(id).Name(name).Selected(on).H(el.Dp(tileH)).Px(tilePx).Rounded(tileRadius).Bg(bg).TextColor(ink).
				Row().Items(el.Center).Gap(10).CursorPointer().OnClick(fn).Child(
				icon(cx, ic, 18, ink),
				el.Text(label).TextSize(13).Medium().MaxLines(1).Grow(),
			)
		}

		header := el.Div().NoShrink().Row().Items(el.Center).Gap(8).Child(
			el.Div().Size(el.Dp(7)).NoShrink().Rounded(3.5).Bg(colOnline),
			el.Text(s.conn.Title()).TextSize(15).Bold().MaxLines(1).Grow(),
			closeBtn,
		)

		modeSeg := func(id, name, label, ic string, mode pointerMode) el.Element {
			on := s.screen.mode == mode
			bg, ink := color.NRGBA{}, colChromeDim
			if on {
				bg, ink = colAccent, colWhite
			}
			segH := float32(36)
			if short {
				segH = 32
			}
			if maxH < 260 {
				segH = 30
			}
			return control().ID(id).Name(name).Selected(on).Grow().W(el.Dp(0)).H(el.Dp(segH)).Rounded(10).Bg(bg).TextColor(ink).
				Row().Items(el.Center).Center().Gap(6).CursorPointer().OnClick(func() { s.screen.setMode(mode) }).Child(
				icon(cx, ic, 16, ink),
				el.Text(label).TextSize(13).Medium().MaxLines(1),
			)
		}
		modeTrack := el.Div().Row().Items(el.Center).Gap(4).P(3).Rounded(13).Bg(color.NRGBA{R: 255, G: 255, B: 255, A: 12}).Child(
			modeSeg("cc-trackpad", "Trackpad mode", "Trackpad", "trackpad", modeTrackpad),
			modeSeg("cc-touch", "Touch mode", "Touch", "hand", modeTouch),
		)

		zoom := s.screen.zoom
		if zoom == 0 {
			zoom = 1
		}
		percentage := s.screen.scale * 100
		if s.screen.onCanvas != nil {
			percentage = zoom * 100
		}
		adjustZoom := func(value float32) {
			s.screen.cancelTouch()
			s.screen.zoom = max(0.5, min(4, value))
			s.screen.transform(s.screen.viewSize)
		}
		zoomBtn := func(id, name, label string, disabled bool, fn func()) el.Element {
			zH := float32(34)
			if short {
				zH = 30
			}
			if maxH < 260 {
				zH = 26
			}
			return control().ID(id).Name(name).H(el.Dp(zH)).MinW(el.Dp(38)).Px(10).Rounded(9).Center().
				Bg(color.NRGBA{R: 255, G: 255, B: 255, A: 14}).TextColor(colOnChrome).CursorPointer().
				Disabled(disabled).OnClick(fn).Child(el.Text(label).TextSize(13).Medium())
		}
		zoomBar := el.Div().Row().Items(el.Center).Gap(6).P(4).Rounded(13).Bg(color.NRGBA{R: 255, G: 255, B: 255, A: 10}).Child(
			zoomBtn("cc-zoom-out", "Zoom out", "−", zoom <= 0.5, func() { adjustZoom(zoom - 0.25) }),
			control().ID("tb-zoom").Name("Zoom").MinH(el.Dp(30)).Grow().Center().CursorPointer().OnClick(func() { s.toggle("zoom") }).Child(el.Text(fmt.Sprintf("%.0f%%", percentage)).TextSize(13).Mono().Medium()),
			zoomBtn("cc-zoom-in", "Zoom in", "+", zoom >= 4, func() { adjustZoom(zoom + 0.25) }),
			zoomBtn("cc-zoom-reset", "Reset zoom", "Reset", zoom == 1, func() { adjustZoom(1) }),
		)

		// Four columns keep the whole grid on one row when the keyboard leaves
		// almost no vertical space.
		gridLabels := [4]string{"Display", "Refresh", "Input Keys", "Info"}
		if maxH < 260 {
			// Keep every row at its minimum touch height by dropping the zoom
			// bar (pinch still zooms) instead of shrinking the controls.
			gridLabels = [4]string{"View", "Sync", "Keys", "Info"}
		}
		grid := el.Div().Grid(2).Gap(tileGap).Child(
			tile("tb-display", "Display settings", gridLabels[0], "monitor", false, func() { s.toggle("display") }),
			tile("tb-refresh", "Refresh screen", gridLabels[1], "refresh", false, func() { s.refresh(); s.setToolbarHidden(true) }),
			tile("tb-input", "Input mode", gridLabels[2], "keyboard", false, func() { s.toggle("input") }),
			tile("session-info-toggle", "Show connection information", gridLabels[3], "info", false, func() {
				s.showInfo, s.panel, s.showHelp, s.introDismissed = true, "", false, true
			}),
		)
		if maxH < 260 {
			grid.Grid(4)
		}

		footer := el.Div().Row().Items(el.Center).Gap(tileGap)
		if s.a.enterPiP != nil {
			footer.Child(control().ID("tb-pip").Name("Picture-in-Picture").Grow().W(el.Dp(0)).H(el.Dp(38)).Rounded(11).
				Bg(tileBg).Row().Items(el.Center).Center().Gap(6).CursorPointer().OnClick(func() {
				s.setToolbarHidden(true)
				size := s.size
				if size.X <= 0 || size.Y <= 0 {
					size = image.Pt(16, 9)
				}
				s.a.enterPiP(size.X, size.Y)
			}).Child(icon(cx, "pip", 15, colOnChrome), el.Text("PiP").TextSize(12.5).Medium()))
		}
		if maxH < 260 {
			// The zoom bar does not fit: keep one compact button that opens the
			// zoom subpage with the same live percentage.
			footer.Child(control().ID("tb-zoom").Name("Zoom").Grow().W(el.Dp(0)).H(el.Dp(tileH - 8)).Rounded(11).
				Bg(tileBg).Row().Items(el.Center).Center().Gap(6).CursorPointer().OnClick(func() { s.toggle("zoom") }).
				Child(icon(cx, "zoom", 15, colOnChrome), el.Text(fmt.Sprintf("%.0f%%", percentage)).TextSize(12.5).Medium()))
		}
		footer.Child(control().ID("tb-help").Name("Help").Grow().W(el.Dp(0)).H(el.Dp(tileH - 8)).Rounded(11).
			Bg(tileBg).Row().Items(el.Center).Center().Gap(6).CursorPointer().OnClick(func() {
			s.showHelp, s.panel, s.showInfo, s.introDismissed = true, "", false, true
		}).Child(icon(cx, "help", 15, colOnChrome), el.Text("Gestures").TextSize(12.5).Medium()))

		card = sessionPanelSurface("Session toolbar").ID("session-toolbar").W(el.Dp(panelW)).MaxH(el.Dp(maxH)).P(pad).Gap(gap)
		if short {
			// Pin the surface so shallow viewports keep their rounded corners and
			// scroll the controls instead of running under the key bar.
			card.H(el.Dp(maxH))
		}
		controls := []el.Element{modeTrack, zoomBar, grid, footer}
		if maxH < 260 {
			controls = []el.Element{modeTrack, grid, footer}
		}
		card.Child(
			header,
			el.Div().Name("Session controls").MaxH(el.Dp(max(0, maxH-2*pad-30-gap-2))).ScrollY().Scrollbars(el.ScrollbarHidden).Child(el.Div().Gap(gap).Child(controls...)),
		)
	}

	scrim := control().Name("Dismiss toolbar").Absolute().Top(0).Bottom(0).Left(0).Right(0).
		OnClick(func() { s.setToolbarHidden(true) })
	// Absorb taps on non-button areas of the card so tapping labels/gaps inside
	// Connection Info or other subviews never falls through to the dismiss scrim.
	card = el.Div().Focusable(false).OnClick(func() {}).Child(card)
	return el.Div().Absolute().Top(0).Bottom(0).Left(0).Right(0).Child(
		scrim,
		el.Div().Absolute().Top(top).Right(right).Child(card),
	)
}

func (s *sessionView) toggle(p string) {
	s.showInfo, s.showHelp = false, false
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
	label := func(t string) el.Element { return el.Text(t).TextSize(11).TextColor(colChromeDim) }
	panel := s.toolPanel(cx, "Display settings panel", "Display")
	if s.conn.Proto == connection.ProtocolRDP {
		panel.Child(rdpScalePicker("session-rdp-scale-", s.conn.RDPScale, true, s.next != nil, s.changeRDPScale))
	}
	panel.Child(s.choices("Quality", [][2]string{{connection.QualityAuto, "Auto"}, {connection.QualitySmooth, "Fast"}, {connection.QualityClear, "Lossless"}}, s.conn.Quality, s.changeQuality),
		el.Text("Reconnects to apply. Auto streams video; Fast saves bandwidth; Lossless keeps detail.").TextSize(11).TextColor(colChromeDim).LineHeight(1.4),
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
		panel.Child(el.Div().Row().Gap(8).Child(
			el.Div().Grow().Gap(2).Child(
				el.Text("Stream at half resolution").TextSize(12).Medium(),
				el.Text("Lower resolution reduces bandwidth.").TextSize(11).TextColor(colChromeDim).LineHeight(1.4),
			),
			sw.Render(cx),
		))
	}
	if s.notice != "" {
		panel.Child(el.Div().Row().Gap(6).Child(
			el.Text(s.notice).Grow().W(el.Dp(0)).TextSize(11).TextColor(colChromeDim),
			s.copyButton(cx, "display-copy-message", "Copy session message", func() string { return s.notice }),
		))
	}
	if l := s.desktop; l != nil && len(l.Screens) > 1 {
		chips := el.Div().Row().Wrap().Gap(6)
		chip := func(id uint32, all bool, name string) {
			on := !s.displaySelected && all || s.displaySelected && !all && s.displayID == id
			chips.Child(choiceControl(on, true).ID(fmt.Sprintf("rfb-display-%v-%d", all, id)).H(el.Dp(sessionControlSize)).Px(10).Rounded(8).Center().CursorPointer().Name(name).OnClick(func() {
				s.displayID, s.displaySelected = id, !all
				s.applyDesktopSelection()
				s.saveDesktopSelection()
			}).Child(el.Text(name).TextSize(12)))
		}
		chip(0, true, "All Displays")
		for i, d := range l.Screens {
			chip(d.ID, false, fmt.Sprintf("Display %d", i+1))
		}
		panel.Child(el.Div().Gap(6).Child(label("Remote Displays"), chips))
	}
	if l := s.layout; l != nil && len(l.Displays) > 1 {
		chips := el.Div().Row().Wrap().Gap(6)
		chip := func(id uint32, name string) {
			on := l.Current == id
			b := choiceControl(on, true).ID(fmt.Sprint("disp-", id)).H(el.Dp(sessionControlSize)).Px(10).Rounded(8).Center().CursorPointer().Name(name).
				OnClick(func() {
					if c := s.client; c != nil {
						go func() {
							if err := c.SelectDisplay(id); err != nil {
								s.report("Couldn't switch displays: " + err.Error())
							}
						}()
					}
				}).Child(el.Text(name).TextSize(12))
			chips.Child(b)
		}
		for i, d := range l.Displays {
			name := d.Name
			if name == "" {
				name = fmt.Sprintf("Display %d", i+1)
			}
			if d.Main {
				name += " (Primary)"
			}
			chip(d.ID, name)
		}
		if !l.SingleDisplayOnly {
			chip(rfb.AllDisplays, "All Displays")
		}
		panel.Child(el.Div().Gap(6).Child(label("Remote Displays"), chips))
	}
	return panel
}

func (s *sessionView) refresh() {
	s.panel = ""
	if s.screen.keyboard {
		s.screen.focusKeyboard()
	}
	if s.canRetryMedia() {
		s.a.resumeSession()
		s.setNotice("Retrying high-performance streaming…", true)
		return
	}
	if c := s.client; c != nil {
		go func() {
			if err := c.Refresh(); err != nil {
				s.report("Couldn't refresh the screen: " + err.Error())
			}
		}()
	}
}

// A failed media negotiation disables the media encoding for that connection.
// Start a fresh connection on an explicit refresh so Auto can negotiate again.
func (s *sessionView) canRetryMedia() bool {
	return s.conn.Proto == connection.ProtocolMac && s.conn.Quality == connection.QualityAuto && s.media.Fallback != "" && s.client != nil && !s.connecting
}

func (s *sessionView) setNotice(message string, autoHide bool) {
	s.notice = message
	s.noticeAutoHide = autoHide && message != ""
	s.noticeRevision++
}

func (s *sessionView) report(message string) {
	core.Update(func() {
		if s.a.sess == s {
			s.setNotice(message, false)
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

func (s *sessionView) microphoneControl(cx *el.Context, root *el.DivEl) {
	client := s.client
	if client == nil {
		return
	}
	route, active := client.MicrophoneStatus()
	if s.hasMobileMicrophone() || s.panel == "input" || active {
		cx.Poll(&s.micPoll, 300*time.Millisecond, func() bool { next, on := client.MicrophoneStatus(); return next != route || on != active })
	}
	if s.a.desktop && active && s.panel != "input" {
		position := el.Div().Absolute().Right(12)
		position.Bottom(12)
		root.Child(position.Child(sessionAction(cx, "mic-live", "Microphone on · Stop", "", true, 36, 12, 16, client.StopMicrophone)))
	}
}
