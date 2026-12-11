package ui

import (
	"fmt"
	"image/color"
	"math"
	"path"
	"strings"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/connection"
)

// Terminals keep their tabs on desktop; mobile/iPad uses unified full-bleed
// canvases with floating top Liquid Glass chrome across SSH, VNC, Mac and RDP.
func (s *sessionView) sessionHeader(cx *el.Context, center el.Element) el.Element {
	bar := el.Div().Name("Session navigation").Row().NoShrink().H(el.Dp(44)).Px(8).Pl(52).Pr(88).Gap(6).Items(el.Center).Bg(colChrome).TextColor(colOnChrome)
	if s.a.desktop {
		if s.a.titleNavigation {
			bar.Pl(10).Pr(10)
		} else {
			bar.Pl(8).Child(s.desktopNavigation(cx))
		}
	}
	return bar.Child(el.Div().W(el.Dp(0)).Grow().Child(center))
}

// shortSSHTabTitle turns verbose shell prompts like
// "ityike@Mac-mini:~/Code/go/src/github.com/dyike/mirage" into a crisp tab label
// like "mirage" (or "~"), while keeping app titles like "agy" or "π - keel" intact.
func shortSSHTabTitle(raw, fallback string) string {
	title := strings.TrimSpace(raw)
	if title == "" {
		return fallback
	}
	if at := strings.IndexByte(title, '@'); at > 0 {
		if colon := strings.IndexByte(title[at:], ':'); colon > 0 {
			dir := strings.TrimSpace(title[at+colon+1:])
			if dir == "~" || dir == "/" || dir == "" {
				return fallback
			}
			if base := path.Base(strings.TrimRight(dir, "/")); base != "" && base != "." && base != "/" {
				return base
			}
		}
	}
	return title
}

const desktopTopChromeAutoHide = 3500 * time.Millisecond

func (s *sessionView) revealDesktopTopBar() {
	s.topChromeInit = true
	s.topChromeVisibleUntil = time.Now().Add(desktopTopChromeAutoHide)
	s.topChromeRev++
}

func (s *sessionView) hideDesktopTopBar() {
	s.topChromeInit = true
	s.topChromeVisibleUntil = time.Time{}
	s.topChromeRev++
}

func (s *sessionView) desktopTopBarPinned() bool {
	return s.connecting || s.sshEnded != "" || s.showInfo || s.showHelp || s.panel != "" || !s.hideBar
}

func (s *sessionView) desktopTopBarVisible() bool {
	if !s.topChromeInit {
		s.revealDesktopTopBar()
	}
	if s.desktopTopBarPinned() {
		return true
	}
	return !s.topChromeVisibleUntil.IsZero() && time.Now().Before(s.topChromeVisibleUntil)
}

var sessionAccentColors = []color.NRGBA{
	theme.RGB(0x34C759), // Green
	theme.RGB(0x0A84FF), // Blue
	theme.RGB(0xFF9F0A), // Orange
	theme.RGB(0xBF5AF2), // Purple
	theme.RGB(0xFF375F), // Pink
	theme.RGB(0x64D2FF), // Cyan
	theme.RGB(0xFFD60A), // Yellow
	theme.RGB(0x5E5CE6), // Indigo
}

func (a *App) sessionColor(target *sessionView) color.NRGBA {
	if a == nil || target == nil {
		return colOnline
	}
	sessions := a.allSessions()
	if len(sessions) < 2 {
		return colOnline
	}
	for i, s := range sessions {
		if s == target {
			return sessionAccentColors[i%len(sessionAccentColors)]
		}
	}
	return colOnline
}

// A visible session control can be smaller than its enclosing touch target.
func sessionGlassFace(cx *el.Context, glyph string, diameter, iconSize float32) *el.DivEl {
	return darkGlass(el.Div().Size(el.Dp(diameter)).Rounded(diameter / 2).Center()).
		Child(icon(cx, glyph, iconSize, colOnChrome))
}

func (s *sessionView) sessionCorners(cx *el.Context) el.Element {
	if s.a.inPiP() {
		return el.Div().Hidden(true)
	}
	glassBtn := func(name, glyph string, fn func()) el.Element {
		face := sessionGlassFace(cx, glyph, 34, 17)
		return control().Name(name).Size(el.Dp(38)).NoShrink().Center().CursorPointer().OnClick(fn).Child(face)
	}
	if !s.a.desktop {
		w, h := cx.ViewportSize()
		topInset := 4 + s.a.safeTop
		sideInset := float32(12)
		if s.a.isPhoneLandscape(w, h) {
			// In iPhone landscape, safeTop is 0 and the top corners are curved (~55pt radius).
			// Place corner buttons concentrically inside the curved bezel without over-indenting.
			topInset = max(12, s.a.safeTop+8)
			sideInset = 20
		}
		// VNC / Mac / RDP / SSH: auto-hide the top bar after 3.5s into a minimal
		// top-center pull-down handle so neither the remote OS menu bar nor the
		// top terminal lines are obscured. Tap or pull down to reveal; swipe up to dismiss.
		// A shallow keyboard viewport leaves room for only one set of controls.
		// The open Control Center owns that space until it is dismissed.
		if s.conn.Proto != connection.ProtocolSSH && !s.hideBar && !s.autoHideBar {
			if top, _ := s.controlCenterBounds(cx); top < topInset+38 {
				return el.Div().Hidden(true)
			}
		}
		if !s.desktopTopBarVisible() {
			var dragStartY float32
			return el.Div().Absolute().Top(s.a.safeTop).Left(0).Right(0).H(el.Dp(18)).Center().Child(
				control().Name("Show top controls").W(el.Dp(96)).H(el.Dp(18)).Center().CursorPointer().
					OnClick(s.revealDesktopTopBar).
					DragAccept(func(dx, dy float32) bool { return dy > 0 && math.Abs(float64(dy)) > math.Abs(float64(dx)) }).
					OnDrag(func(ev el.DragEvent) {
						switch ev.Kind {
						case el.DragStart:
							dragStartY = ev.Y
						case el.DragMove:
							if ev.Y-dragStartY >= 10 {
								s.revealDesktopTopBar()
							}
						}
					}).
					Child(
						el.Div().W(el.Dp(40)).H(el.Dp(4)).Rounded(2).
							Bg(color.NRGBA{R: 255, G: 255, B: 255, A: 165}).
							Border(0.5, color.NRGBA{R: 0, G: 0, B: 0, A: 110}),
					),
			)
		}

		if !s.desktopTopBarPinned() {
			cx.AfterEnabled("desktop-top-chrome-hide", s.topChromeRev, desktopTopChromeAutoHide, func() {})
		}
		var barDragStartY float32
		floatingBar := el.Div().Name("Session floating bar").Absolute().Top(topInset).Left(sideInset).Right(sideInset).Row().Items(el.Center).Gap(6).
			DragAccept(func(dx, dy float32) bool { return dy < 0 && math.Abs(float64(dy)) > math.Abs(float64(dx)) }).
			OnDrag(func(ev el.DragEvent) {
				switch ev.Kind {
				case el.DragStart:
					barDragStartY = ev.Y
				case el.DragMove:
					if ev.Y-barDragStartY <= -10 {
						s.hideDesktopTopBar()
					}
				}
			})
		sessions := s.a.allSessions()
		singleDesktop := len(sessions) <= 1 && s.conn.Proto != connection.ProtocolSSH
		if singleDesktop {
			sideW := float32(38)
			hasDisconnect := s.terminalView != nil || s.hideBar || s.autoHideBar || s.hasRemoteNavigation()
			if hasDisconnect {
				sideW = 78
			}
			return floatingBar.Child(
				el.Div().Row().Items(el.Center).W(el.Dp(sideW)).NoShrink().Child(
					glassBtn("Switch sessions", "sessions", func() { s.revealDesktopTopBar(); s.a.openSessionPicker() }),
				),
				el.Div().W(el.Dp(0)).Grow().Center().Child(s.floatingDesktopPill(cx)),
				el.Div().Row().Items(el.Center).Justify(el.End).Gap(2).W(el.Dp(sideW)).NoShrink().Child(
					glassBtn("Settings", "settings", func() { s.revealDesktopTopBar(); s.a.openSettings() }),
					s.cornerDisconnect(cx, glassBtn),
				),
			)
		}

		return floatingBar.Child(
			glassBtn("Switch sessions", "sessions", func() { s.revealDesktopTopBar(); s.a.openSessionPicker() }),
			s.mobileSessionTabStrip(cx),
			el.Div().Row().Items(el.Center).Gap(2).NoShrink().Child(
				glassBtn("Settings", "settings", func() { s.revealDesktopTopBar(); s.a.openSettings() }),
				s.cornerDisconnect(cx, glassBtn),
			),
		)
	}
	bar := el.Div().Absolute().Top(2).Left(4).Right(4).Row().Justify(el.End)
	if !s.a.titleNavigation {
		bar.Child(el.Div().Row().Items(el.Center).Child(
			glassBtn("Settings", "settings", s.a.openSettings),
			s.cornerDisconnect(cx, glassBtn),
		))
	}
	return bar
}

// cornerDisconnect keeps a Disconnect affordance in the floating chrome only
// when the toolbar cannot provide one: either it is collapsed, or the protocol
// relies on remote navigation and hides the toolbar's Disconnect.
func (s *sessionView) cornerDisconnect(_ *el.Context, glassBtn func(string, string, func()) el.Element) el.Element {
	// Terminals have no toolbar at all, so their chrome always carries it.
	if !(s.terminalView != nil || s.hideBar || s.autoHideBar || s.hasRemoteNavigation()) {
		return el.Div()
	}
	return glassBtn("Disconnect", "disconnect", func() { s.revealDesktopTopBar(); s.a.disconnect() })
}

// mobileSessionTabStrip renders a unified horizontal tab strip for all open
// sessions (VNC, Mac, RDP, and SSH) with per-session color dots matching the
// bottom pager pill.
func (s *sessionView) mobileSessionTabStrip(cx *el.Context) el.Element {
	if s.terminal != nil && s.conn.SSHKeepSession {
		if s.sshMetadataAt.IsZero() {
			s.refreshSSHMetadata()
		}
		cx.Poll(&s.sshMetadataAt, 10*time.Second, func() bool { s.refreshSSHMetadata(); return false })
	}
	sessions := s.a.allSessions()
	if len(sessions) == 0 {
		sessions = []*sessionView{s}
	}
	sshTabs := s.a.sshTabList()
	sshIndex := make(map[*sessionView]int, len(sshTabs))
	for i, t := range sshTabs {
		sshIndex[t] = i + 1
	}

	row := el.Div().Row().Items(el.Center).Gap(5).NoShrink()
	for _, target := range sessions {
		t := target
		active := t == s.a.sess
		isSSH := t.conn.Proto == connection.ProtocolSSH

		shortTitle := t.conn.Title()
		busy := false
		if isSSH {
			rawTitle, _ := t.terminalTabDetails()
			caption, b := terminalTabActivity(rawTitle)
			busy = b
			shortTitle = shortSSHTabTitle(caption, t.conn.Title())
		}

		var dot el.Element
		if isSSH && busy {
			dot = kit.Spinner().Size(10).Label("").Color(colOnChrome).Render(cx)
		} else {
			dotCol := s.a.sessionColor(t)
			if t.connecting || t.sshEnded != "" {
				dotCol = colOffline
			} else if !active {
				dotCol.A = 190
			}
			dot = el.Div().Size(el.Dp(6)).NoShrink().Rounded(3).Bg(dotCol)
		}

		pillBg := color.NRGBA{R: 32, G: 35, B: 42, A: 195}
		pillBorder := color.NRGBA{R: 255, G: 255, B: 255, A: 22}
		textCol := colChromeDim
		if active {
			pillBg = color.NRGBA{R: 54, G: 59, B: 70, A: 235}
			pillBorder = color.NRGBA{R: 255, G: 255, B: 255, A: 54}
			textCol = colWhite
		}

		tabChip := el.Div().Row().Items(el.Center).NoShrink().H(el.Dp(32)).Rounded(16).Bg(pillBg).Border(1, pillBorder)
		if isSSH {
			idx := sshIndex[t]
			if idx == 0 {
				idx = 1
			}
			label := fmt.Sprintf("%d · %s", idx, t.conn.Title())
			if t.conn.SSHKeepSession {
				label += " · " + t.conn.SSHSession
			}
			mainBtn := control().ID(fmt.Sprint("ssh-tab-", t.sshTabID)).Name("SSH tab: " + label).Selected(active).
				Row().Items(el.Center).Gap(5).H(el.Dp(32)).Px(11).MaxW(el.Dp(130)).CursorPointer().
				OnClick(func() {
					s.revealDesktopTopBar()
					if active {
						host := t.conn
						s.a.sshNewTab = true
						s.a.sshNewTabHost = &host
						s.a.loadSSHSessionDetails()
						return
					}
					s.a.selectSession(t)
				})
			if dot != nil {
				mainBtn.Child(dot)
			}
			mainBtn.Child(el.Text(shortTitle).TextSize(12.5).Medium().TextColor(textCol).MaxLines(1))
			tabChip.Child(mainBtn)
			if active && len(sshTabs) > 1 {
				tabChip.Child(control().ID(fmt.Sprint("ssh-tab-", t.sshTabID, "-close")).Name("Close SSH tab: " + label).
					Size(el.Dp(24)).NoShrink().Center().CursorPointer().
					OnClick(func() { s.revealDesktopTopBar(); s.a.closeSSHTab(t) }).
					Child(icon(cx, "close", 12, colChromeDim)))
			}
		} else {
			mainBtn := control().Name("Session tab: " + t.conn.Title()).Selected(active).
				Row().Items(el.Center).Gap(5).H(el.Dp(32)).Px(11).MaxW(el.Dp(132)).CursorPointer().
				OnClick(func() {
					s.revealDesktopTopBar()
					if active {
						s.showInfo = !s.showInfo
						s.showHelp = false
						s.panel = ""
						return
					}
					s.a.selectSession(t)
				})
			if dot != nil {
				mainBtn.Child(dot)
			}
			mainBtn.Child(el.Text(shortTitle).TextSize(12.5).Medium().TextColor(textCol).MaxLines(1))
			tabChip.Child(mainBtn)
		}
		row.Child(tabChip)
	}
	if s.conn.Proto == connection.ProtocolSSH {
		row.Child(
			control().ID("ssh-new-tab").Name("New SSH tab").Size(el.Dp(32)).NoShrink().Rounded(16).
				Bg(color.NRGBA{R: 32, G: 35, B: 42, A: 195}).Border(1, color.NRGBA{R: 255, G: 255, B: 255, A: 28}).
				Center().CursorPointer().OnClick(func() { s.revealDesktopTopBar(); s.a.sshNewTabHost = nil; s.a.sshNewTab = true }).
				Child(icon(cx, "plus", 15, colOnChrome)),
		)
	}
	return el.Div().ID("ssh-tab-scroll").Name("Active session pill").W(el.Dp(0)).Grow().ScrollX().Scrollbars(el.ScrollbarHidden).Child(row)
}

func (s *sessionView) floatingDesktopPill(cx *el.Context) el.Element {
	dotCol := s.a.sessionColor(s)
	if s.connecting {
		dotCol = colOffline
	}
	return el.Div().Name("Active session pill").Child(darkGlass(control().Name("Session overview").Row().Items(el.Center).Gap(6).H(el.Dp(32)).Px(12).MaxW(el.Dp(180)).Rounded(16).TextColor(colOnChrome)).
		CursorPointer().
		OnClick(func() {
			s.showInfo = !s.showInfo
			s.showHelp = false
			s.panel = ""
		}).Child(
		el.Div().Size(el.Dp(6)).NoShrink().Rounded(3).Bg(dotCol),
		el.Text(s.conn.Title()).TextSize(12.5).Medium().MaxLines(1),
	))
}
func (s *sessionView) hasRemoteNavigation() bool {
	return !s.a.desktop && (s.conn.Proto == connection.ProtocolVNC || s.conn.Proto == connection.ProtocolRDP || s.conn.Proto == connection.ProtocolMac)
}

func (s *sessionView) desktopNavigation(cx *el.Context) el.Element {
	return el.Div().Row().Items(el.Center).Gap(4).NoShrink().Child(
		s.a.lib.sessionSidebarToggle(cx),
		s.tool(cx, "session-switch", "Switch sessions", "sessions", s.a.sessionPicker, s.a.openSessionPicker),
	)
}

const (
	sessionPagerInset  = 6
	sessionPagerHeight = 40
)

// sessionPagerPill renders an Apple Weather-style bottom page-indicator
// micro-pill when multiple sessions are active. It appears when switching or
// scrubbing sessions and auto-hides after 3 seconds of inactivity, leaving a
// subtle bottom-center swipe/tap zone to wake or switch sessions anytime.
func (s *sessionView) sessionPagerPill(cx *el.Context) el.Element {
	if s.a.desktop || s.a.inPiP() {
		return nil
	}
	sessions := s.a.allSessions()
	if len(sessions) < 2 {
		return nil
	}
	visible := s.a.pagerDragging || (!s.a.pagerVisibleUntil.IsZero() && time.Now().Before(s.a.pagerVisibleUntil))
	if visible && !s.a.pagerDragging {
		cx.AfterEnabled("session-pager-hide", s.a.pagerRevealRev, 3*time.Second, func() {})
	}

	onDrag := func(ev el.DragEvent) {
		switch ev.Kind {
		case el.DragStart:
			s.a.pagerDragging = true
			s.a.pagerDragStartX = ev.X
			s.a.revealSessionPager()
		case el.DragMove:
			if !s.a.pagerDragging {
				return
			}
			dx := ev.X - s.a.pagerDragStartX
			if dx <= -24 {
				s.a.stepActiveSession(1)
				s.a.pagerDragStartX = ev.X
			} else if dx >= 24 {
				s.a.stepActiveSession(-1)
				s.a.pagerDragStartX = ev.X
			}
		case el.DragEnd:
			s.a.pagerDragging = false
			s.a.revealSessionPager()
		}
	}

	bottom := float32(sessionPagerInset) + s.a.safeBottom
	if s.keyBarVisible() {
		dockBottom := float32(0)
		if !s.a.softwareKeyboardActive {
			dockBottom = min(14, s.a.safeBottom)
		}
		bottom = s.keyboardDockHeight(cx) + 4 + dockBottom
	}

	// Full-width bottom swipe strip so horizontal swiping anywhere along the
	// bottom edge switches sessions 100% reliably (like iOS Home Indicator swipe).
	strip := el.Div().Absolute().Bottom(bottom).Left(0).Right(0).H(el.Dp(sessionPagerHeight)).Center().
		DragAccept(func(dx, dy float32) bool { return math.Abs(float64(dx)) > math.Abs(float64(dy)) }).
		OnDrag(onDrag)

	if !visible {
		// Subtle resting pill with clear dots legible on both light VNC and dark SSH,
		// same height as the active pill so waking it never jumps or pops a focus ring.
		restDots := control().Name("Session pager wake").Row().Items(el.Center).Gap(7).H(el.Dp(28)).Px(14).Rounded(14).
			Bg(color.NRGBA{R: 20, G: 22, B: 26, A: 115}).
			CursorPointer().OnClick(s.a.revealSessionPager)
		for _, item := range sessions {
			dotCol := s.a.sessionColor(item)
			dot := el.Div().Rounded(2.5)
			if item == s.a.sess {
				dotCol.A = 230
				dot.W(el.Dp(15)).H(el.Dp(5)).Bg(dotCol)
			} else {
				dotCol.A = 135
				dot.Size(el.Dp(5)).Bg(dotCol)
			}
			restDots.Child(dot)
		}
		return strip.Child(restDots)
	}

	scrubbing := s.a.pagerDragging
	dots := el.Div().Row().Items(el.Center).Gap(2)
	for _, item := range sessions {
		target := item
		active := target == s.a.sess
		dotCol := s.a.sessionColor(target)
		dot := el.Div().Rounded(3)
		if active {
			dotCol.A = 255
			dot.W(el.Dp(16)).H(el.Dp(5.5)).Bg(dotCol)
		} else {
			dotCol.A = 165
			if scrubbing {
				dotCol.A = 210
			}
			dot.Size(el.Dp(5.5)).Bg(dotCol)
		}
		dots.Child(control().Name("Session page: " + target.conn.Title()).MinW(el.Dp(24)).H(el.Dp(28)).Px(5).Center().CursorPointer().
			OnClick(func() { s.a.selectSession(target) }).Child(dot))
	}
	pill := darkGlass(el.Div().Name("Session pager").Row().Items(el.Center).H(el.Dp(28)).Px(10).Rounded(14)).Child(dots)
	return strip.Child(pill)
}
