package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"runtime"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/motion"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/mobilebackground"
	"github.com/dyike/mirage/internal/session"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// session is one open connection: the remote screen, full bleed, with a
// floating toolbar, its panels and the special-key bar.
type sessionView struct {
	skydive                *skydiveSession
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
	infoPinned      bool
	infoHUD         floatingFabState
	infoHUDSize     f32.Point
	media           rfb.MediaDiagnostics
	serverScale     bool
	// scaleSwitch lives as long as the session: a switch's identity is
	// its pointer, and a new one each frame never completes a tap.
	scaleSwitch           *kit.SwitchView
	swapAltSwitch         *kit.SwitchView
	scaleRemote           func(float64) error // tests; nil sends to the client
	hideBar               bool
	topChromeVisibleUntil time.Time
	topChromeRev          uint64
	topChromeInit         bool
	sidebarCollapsed      bool
	detectedAgent         string
	sidebarMotion         motion.Value
	autoHideBar           bool
	chromeSpace           f32.Point
	barPosition           f32.Point // horizontal centre and top edge, in dp
	barEdge               toolbarEdge
	barPlaced             bool
	barDrag               toolbarDrag
	kbdFab                floatingFabState
	micFab                floatingFabState
	showFn                bool
	showNumbers           bool
	showSymbols           bool
	showMore              bool
	showShortcuts         bool
	keyboardCollapsed     bool
	specialKeys           bool
	dockMove              floatingFabState
	dockIdle              bool
	dockViewport          f32.Point // viewport before the IME reduces the available height
	showExtra             bool
	dockPressedID         string
	dockPressPos          f32.Point
	dockRepeatedID        string
	dockRepeatAt          time.Time
	dockPressTags         map[string]*byte
	password              string
	next                  *connection.Profile
	inputHint             string
	inputHintUntil        time.Time
	notice                string
	noticeAutoHide        bool
	noticeRevision        uint64
	copied                string // copy control currently showing feedback
	copyRevision          uint64
	introDismissed        bool
	showHelp              bool
	desktopKeys           bool
	// Adaptive desktops follow the view; resizes settle before one is sent.
	resizeTimer *time.Timer
	resizeTo    image.Point
	reconnect   int // this connection's reconnect attempt; 0 for a fresh one
}

const remoteResizeDelay = 400 * time.Millisecond

// remoteCanvas runs under the frame lock when the view's canvas changes.
func (s *sessionView) remoteCanvas(size image.Point) {
	if s.skydive != nil {
		return
	}
	s.resizeTo = size
	if s.resizeTimer != nil {
		s.resizeTimer.Stop()
	}
	s.resizeTimer = time.AfterFunc(remoteResizeDelay, func() { core.Update(s.resizeRemote) })
}

func (s *sessionView) resizeRemote() {
	if s.a.sess != s || s.client == nil || s.skydive != nil {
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
	s.screen.dockReserve = 0
	s.screen.keyboardBar = image.Rectangle{}
	s.screen.keyboardFocusPadding = 0
	s.screen.keyboardTopInset = 0
	bar := s.toolbarGeometry(cx, s.hideBar || s.autoHideBar)
	if !bar.collapsed && bar.at.Y <= 56 {
		s.screen.keyboardTopInset = int((bar.at.Y + bar.size.Y + 12) * cx.PixelScale())
	}
	if s.keyBarVisible() && s.screen.keyboard {
		s.screen.keyboardFocusPadding = int(12 * cx.PixelScale()) // breathing room around the focus point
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
		s.screen.keyboardFocusPadding, s.screen.keyboardTopInset = 0, 0
		return s.desktopSession(cx)
	}
	if s.a.inPiP() {
		s.screen.unobscuredCanvas = image.Point{}
		if runtime.GOOS == "ios" {
			return root.Center().Gap(14).P(24).Child(
				el.Div().Size(el.Dp(56)).Rounded(28).Bg(ccTileBg).Center().Child(icon(cx, "pip", 26, colOnChrome)),
				el.Text("Picture-in-Picture Active").TextSize(17).Bold().TextColor(colWhite),
				el.Text(s.conn.Title()+" · Switch apps to keep watching in a floating window.").TextSize(13).TextColor(colChromeDim).Center(),
				control().ID("pip-restore").Name("Restore from Picture-in-Picture").H(el.Dp(40)).Px(20).Rounded(20).
					Bg(colAccent).TextColor(colWhite).Center().CursorPointer().
					OnClick(func() { mobilebackground.StopPictureInPicture() }).
					Child(el.Text("Restore").TextSize(14).Medium()),
			)
		}
		return root.Child(el.Widget(s.screen).Grow())
	}
	if s.a.unobscuredCanvas != nil {
		s.screen.unobscuredCanvas = s.a.unobscuredCanvas()
	}
	canvas := el.Div().Name("Remote desktop canvas").Grow().
		Pt(s.a.safeTop).Pb(s.a.safeBottom).Pl(s.a.safeLeft).Pr(s.a.safeRight).
		Child(el.Widget(s.screen).Grow())
	if s.keyBarVisible() && s.overlayKeys() && s.screen.keyboard && !s.dockMove.drag.active {
		at, _, _, width := s.keyBarBounds(cx)
		at = at.Sub(f32.Pt(s.a.safeLeft, s.a.safeTop))
		s.screen.keyboardBar = image.Rectangle{Min: at.Mul(cx.PixelScale()).Round(), Max: at.Add(f32.Pt(width, s.keyboardDockHeight(cx))).Mul(cx.PixelScale()).Round()}
	} else if s.keyBarVisible() && !s.overlayKeys() {
		canvas.Pb(0)
		// The native safe area moves from the canvas to the bottom of the bar.
		reserved := s.keyboardDockHeight(cx) + s.dockBottomPadding() - s.a.safeBottom
		s.screen.dockReserve = int(math.Round(float64(reserved * cx.PixelScale())))
	}
	root.Child(canvas)
	s.microphoneControl(cx, root)
	if b := s.selectionBubble(cx); b != nil {
		root.Child(b)
	}
	inlineControlCenter := !s.a.desktop && !bar.collapsed
	if s.infoPinned && !inlineControlCenter {
		root.Child(s.pinnedInfoHUD(cx))
	}
	toolbarFits := s.toolbarSpace(cx).Y >= toolbarThickness
	if toolbarFits {
		if !inlineControlCenter {
			root.Child(s.floatingToolbar(cx, bar))
		} else {
			root.Child(control().Name("Dismiss toolbar").Absolute().Top(0).Bottom(0).Left(0).Right(0).OnClick(func() { s.setToolbarHidden(true) }))
		}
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
		root.Child(s.keyboardDock(cx))
	} else {
		root.Child(s.keyboardButton(cx))
	}
	// The menu owns its bounds even when a movable launcher sits underneath.
	if inlineControlCenter && toolbarFits {
		root.Child(s.mobileControlCenter(cx))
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
	if s.a.desktop {
		return overlayNavigationColors().toolButton(cx, id, name, ic, on, fn)
	}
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

func qualityOptions(proto string) [][2]string {
	switch proto {
	case connection.ProtocolMac:
		return [][2]string{{connection.QualityAuto, "Auto"}, {connection.QualitySmooth, "Fast"}, {connection.QualityClear, "Lossless"}}
	case connection.ProtocolRDP:
		return [][2]string{{connection.QualityAuto, "Auto"}, {connection.QualityClear, "No H.264"}}
	default:
		return [][2]string{{connection.QualityAuto, "Auto"}, {connection.QualityClear, "Lossless"}}
	}
}

func qualitySelection(proto, quality string) string {
	if proto != connection.ProtocolMac && quality == connection.QualitySmooth {
		return connection.QualityAuto
	}
	if quality == "" {
		return connection.QualityAuto
	}
	return quality
}

func qualityHint(proto string) string {
	switch proto {
	case connection.ProtocolMac:
		return "Auto streams video; Fast saves bandwidth; Lossless keeps detail."
	case connection.ProtocolRDP:
		return "Auto uses H.264 video; No H.264 uses CPU codecs."
	default:
		return "Auto uses compressed video/JPEG; Lossless keeps crisp pixels."
	}
}

func (s *sessionView) displaySegmented(idPrefix, title, badge string, options [][2]string, selected string, disabled bool, change func(string)) el.Element {
	header := el.Div().Row().Items(el.Center).Child(
		el.Text(title).TextSize(11.5).Medium().TextColor(s.controlColors().muted).Grow(),
	)
	if badge != "" {
		badgeInk := color.NRGBA{R: 255, G: 255, B: 255, A: 115}
		if s.a.unifiedNavigation() {
			badgeInk = colMuted
		}
		header.Child(el.Text(badge).TextSize(10.5).TextColor(badgeInk))
	}
	track := el.Div().Rounded(10).Bg(s.controlColors().track).P(2).Grid(len(options)).Gap(2)
	for _, opt := range options {
		id, label := opt[0], opt[1]
		on := selected == id
		bg, ink := color.NRGBA{}, s.controlColors().muted
		if on {
			bg, ink = colAccent, colWhite
		}
		button := control().Selected(on).ID(idPrefix + id).Name(label).
			H(el.Dp(sessionControlSize)).Rounded(8).Bg(bg).TextColor(ink).Center().CursorPointer().
			Disabled(disabled).OnClick(func() { change(id) }).
			Child(el.Text(label).TextSize(12).Medium().MaxLines(1))
		track.Child(button)
	}
	return el.Div().Gap(6).Child(header, track)
}

func (s *sessionView) displayChip(id, name string, on bool, fn func()) el.Element {
	bg, ink := color.NRGBA{R: 255, G: 255, B: 255, A: 16}, s.controlColors().ink
	if on {
		bg, ink = colAccent, colWhite
	}
	return control().Selected(on).ID(id).Name(name).H(el.Dp(sessionControlSize)).Px(10).Rounded(9).
		Bg(bg).TextColor(ink).Center().CursorPointer().OnClick(fn).
		Child(el.Text(name).TextSize(12).Medium())
}

func (s *sessionView) displayPanel(cx *el.Context) el.Element {
	panel := s.toolPanel(cx, "Display settings panel", "Display")
	divider := func() el.Element { return el.Div().H(el.Dp(0.5)).Bg(s.controlColors().divider) }

	// Group 1: Live, instant display controls (no reconnect).
	liveCard := el.Div().Rounded(14).Bg(s.controlColors().tile).P(10).Gap(10)
	if s.screen.onCanvas != nil {
		liveCard.Child(el.Div().Gap(4).Child(
			el.Div().Row().Items(el.Center).Child(
				el.Text("Scaling").TextSize(11.5).Medium().TextColor(s.controlColors().muted).Grow(),
				el.Div().Px(8).Py(2).Rounded(8).Bg(color.NRGBA{R: 10, G: 132, B: 255, A: 45}).Child(
					el.Text("Adaptive").TextSize(11).Medium().TextColor(colAccent),
				),
			),
			el.Text("Resolution matches your viewport automatically.").TextSize(11).TextColor(s.controlColors().muted).LineHeight(1.35),
		))
	} else {
		liveCard.Child(s.displaySegmented("display-scaling-", "Scaling", "Instant",
			[][2]string{{"0", "Fit"}, {"1", "Fill"}, {"2", "Actual Size"}},
			fmt.Sprint(s.screen.viewMode), false, func(value string) {
				mode := displayFit
				if value == "1" {
					mode = displayFill
				} else if value == "2" {
					mode = displayPixels
				}
				s.screen.setDisplayMode(mode)
			}))
	}

	if l := s.desktop; l != nil && len(l.Screens) > 1 {
		chips := el.Div().Row().Wrap().Gap(6)
		addChip := func(id uint32, all bool, name string) {
			on := !s.displaySelected && all || s.displaySelected && !all && s.displayID == id
			chips.Child(s.displayChip(fmt.Sprintf("rfb-display-%v-%d", all, id), name, on, func() {
				s.displayID, s.displaySelected = id, !all
				s.applyDesktopSelection()
				s.saveDesktopSelection()
			}))
		}
		addChip(0, true, "All Displays")
		for i, d := range l.Screens {
			addChip(d.ID, false, fmt.Sprintf("Display %d", i+1))
		}
		liveCard.Child(divider(), el.Div().Gap(6).Child(
			el.Text("Remote Displays").TextSize(11.5).Medium().TextColor(s.controlColors().muted),
			chips,
		))
	}
	if l := s.layout; l != nil && len(l.Displays) > 1 {
		chips := el.Div().Row().Wrap().Gap(6)
		addChip := func(id uint32, name string) {
			chips.Child(s.displayChip(fmt.Sprint("disp-", id), name, l.Current == id, func() {
				if c := s.client; c != nil {
					go func() {
						if err := c.SelectDisplay(id); err != nil {
							s.report("Couldn't switch displays: " + err.Error())
						}
					}()
				}
			}))
		}
		for i, d := range l.Displays {
			name := d.Name
			if name == "" {
				name = fmt.Sprintf("Display %d", i+1)
			}
			if d.Main {
				name += " (Primary)"
			}
			addChip(d.ID, name)
		}
		if !l.SingleDisplayOnly {
			addChip(rfb.AllDisplays, "All Displays")
		}
		liveCard.Child(divider(), el.Div().Gap(6).Child(
			el.Text("Remote Displays").TextSize(11.5).Medium().TextColor(s.controlColors().muted),
			chips,
		))
	}
	if s.client != nil && s.conn.Proto == connection.ProtocolMac && !s.client.AppleVirtualDisplay {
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
		liveCard.Child(divider(), el.Div().Row().Items(el.Center).Gap(8).Child(
			el.Div().Grow().Gap(2).Child(
				el.Text("Half Resolution").TextSize(12.5).Medium(),
				el.Text("Reduces bandwidth immediately.").TextSize(11).TextColor(s.controlColors().muted).LineHeight(1.35),
			),
			sw.Render(cx),
		))
	}
	panel.Child(liveCard)

	// Group 2: Stream / connection settings (reconnects to apply).
	streamCard := el.Div().Rounded(14).Bg(s.controlColors().tile).P(10).Gap(10)
	streamCard.Child(
		el.Div().Gap(6).Child(
			s.displaySegmented("display-Quality-", "Quality", "Reconnects", qualityOptions(s.conn.Proto), qualitySelection(s.conn.Proto, s.conn.Quality), s.next != nil, s.changeQuality),
			el.Text(qualityHint(s.conn.Proto)).TextSize(11).TextColor(s.controlColors().muted).LineHeight(1.35),
		),
	)
	if s.conn.Proto == connection.ProtocolMac && s.conn.Quality == connection.QualityAuto {
		streamCard.Child(divider(), videoPresetPicker("session-video-", s.conn.VideoPreset, !s.a.unifiedNavigation(), s.next != nil, s.changeVideoPreset))
	}
	if s.conn.Proto == connection.ProtocolRDP {
		streamCard.Child(divider(), rdpScalePicker("session-rdp-scale-", s.conn.RDPScale, !s.a.unifiedNavigation(), s.next != nil, s.changeRDPScale))
	}
	panel.Child(streamCard)

	if s.notice != "" {
		panel.Child(el.Div().Rounded(12).Bg(s.controlColors().tile).P(8).Row().Items(el.Center).Gap(6).Child(
			el.Text(s.notice).Grow().W(el.Dp(0)).TextSize(11).TextColor(s.controlColors().muted),
			s.copyButton(cx, "display-copy-message", "Copy session message", func() string { return s.notice }),
		))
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
	if quality == qualitySelection(s.conn.Proto, s.conn.Quality) {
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
