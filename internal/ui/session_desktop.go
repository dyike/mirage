package ui

import (
	"fmt"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// Only the persistent toolbar and key row reserve canvas space. Transient tools
// overlay the picture without changing its transform or requesting an RDP resize.
func (s *sessionView) desktopSession(cx *el.Context) el.Element {
	width, height := cx.ViewportSize()
	root := el.Div().Grow().Bg(black).TextColor(colOnChrome)
	header := el.Div().Name("Desktop toolbar").Row().H(el.Dp(44)).NoShrink().Px(8).Pl(52).Pr(52).Gap(6).Bg(colChrome)
	if !s.a.titleNavigation {
		header.Pl(8).Child(s.desktopNavigation(cx))
		label := "Collapse menu"
		if s.hideBar {
			label = "Expand menu"
		}
		header.Child(s.tool(cx, "desktop-menu", label, "toolbar", !s.hideBar, s.toggleDesktopMenu))
	}
	if width >= 760 || s.hideBar {
		titleRow := el.Div().Grow().Row().Items(el.Center).Gap(8).Child(el.Text(s.conn.Title()).TextSize(13).Medium())
		if s.rate > 0 {
			hud := fmt.Sprintf("%.0f fps", s.rate)
			titleRow.Child(control().ID("desktop-hud").Name("Connection metrics").Px(7).Py(2).Rounded(6).Bg(colChromeKey).
				TextColor(colChromeDim).CursorPointer().OnClick(func() {
				s.showInfo, s.showHelp, s.panel = !s.showInfo, false, ""
			}).Child(connectionValue(hud).TextSize(11)))
		}
		header.Child(titleRow)
	}
	if !s.hideBar {
		actions := el.Div().Row().Gap(4)
		actions.Child(
			s.desktopAction(cx, "tb-display", "Display", "monitor", s.panel == "display", func() { s.toggle("display") }),
			s.desktopAction(cx, "tb-zoom", "Zoom", "zoom", s.panel == "zoom", func() { s.toggle("zoom") }),
			s.desktopAction(cx, "desktop-keys", "Special keys", "keyboard", s.desktopKeys, s.toggleDesktopKeys),
			s.desktopAction(cx, "tb-input", "Input", "trackpad", s.panel == "input", func() { s.toggle("input") }),
			s.tool(cx, "tb-refresh", "Refresh screen", "refresh", false, s.refresh),
			s.informationButton(cx),
			s.tool(cx, "desktop-help", "Desktop controls", "help", s.showHelp, func() {
				s.showHelp, s.showInfo, s.panel = !s.showHelp, false, ""
			}),
		)
		header.Child(el.Div().Grow().ScrollX().Child(actions))
	}

	if !s.a.titleNavigation {
		root.Child(header)
	}
	if s.desktopKeyRowVisible() {
		root.Child(s.desktopKeyRow(cx))
	}
	body := el.Div().Row().Items(el.Stretch).Grow()
	body.Child(el.Div().Name("Remote desktop canvas").Grow().Child(el.Widget(s.screen).Grow()))
	root.Child(body)
	if s.infoPinned && !s.showInfo {
		root.Child(s.pinnedInfoHUD(cx))
	}
	if v := s.skydive; v != nil {
		if s.screen.uiW != v.size.X || s.screen.uiH != v.size.Y || s.screen.displayBounds() != v.crop {
			s.stopSkydive()
			s.setNotice("Skydive stopped because the remote display changed", true)
		} else {
			if v.marked {
				p := s.screen.localPoint(f32.Pt(float32(v.marker.X), float32(v.marker.Y))).Div(cx.PixelScale())
				body.Child(el.Div().Absolute().Left(p.X-13).Top(p.Y-13).Size(el.Dp(26)).Rounded(13).Border(3, colAccent))
				cx.AfterEnabled("skydive-click", v.markerRev, 2200*time.Millisecond, func() { v.marked = false })
			}
			root.Child(s.skydiveCaption(cx))
		}
	}
	if s.a.unifiedNavigation() {
		if s.panel != "" || s.showHelp || s.showInfo {
			top := float32(8)
			if s.desktopKeyRowVisible() {
				top += 44
			}
			root.Child(control().Name("Dismiss session tools").Absolute().Top(0).Bottom(0).Left(0).Right(0).
				OnClick(func() { s.setToolbarHidden(true) }))
			root.Child(el.Div().Absolute().Right(8).Top(top).OnClick(func() {}).Child(
				s.controlCenterCard(cx, min(300, max(0, width-16)), min(416, max(0, height-top-8))),
			))
		}
	} else if panel := s.desktopToolsPopup(cx, width, height); panel != nil {
		root.Child(panel)
	}
	if s.notice != "" {
		if s.noticeAutoHide {
			rev := s.noticeRevision
			cx.AfterEnabled("desktop-notice-auto-hide", rev, 5*time.Second, func() {
				if s.noticeRevision == rev {
					s.notice, s.noticeAutoHide = "", false
				}
			})
		}
		root.Child(el.Div().Name("Session message").Row().NoShrink().Bg(colChrome).Px(12).Gap(8).Child(
			el.Div().Grow().MaxH(el.Dp(64)).ScrollY().Child(el.Text(s.notice).TextSize(12)),
			s.tool(cx, "desktop-dismiss", "Dismiss session message", "close", false, func() { s.notice, s.noticeAutoHide = "", false }),
		))
	}
	s.microphoneControl(cx, root)
	return root
}

func (s *sessionView) desktopToolsPopup(cx *el.Context, width, height float32) el.Element {
	var panel el.Element
	switch s.panel {
	case "display":
		panel = s.displayPanel(cx)
	case "zoom":
		panel = s.zoomPanel(cx)
	case "input":
		panel = s.inputPanel(cx)
	case "more":
		panel = s.desktopOverflowTools(cx)
	}
	if s.showInfo && s.client != nil {
		s.sampleConnectionStats(cx.Now())
		cx.Poll(&s.infoStats, time.Second, func() bool { return s.sampleConnectionStats(time.Now()) })
		info := el.Div().Name("Connection information").Gap(3)
		for _, field := range s.connectionInfoFields(s.infoStats) {
			info.Child(connectionInfoRow(field))
		}
		panel = info
	}
	if s.showHelp {
		navigation := "Collapse menu hides the tools and special keys. Expand menu restores them. Disconnect ends only this connection."
		panel = el.Div().Gap(12).Child(
			el.Text("Desktop controls").TextSize(14).Bold(),
			el.Text("Use your mouse and physical keyboard directly in the remote desktop. Click the picture to return keyboard focus.").TextSize(12),
			el.Text("Special keys provides shortcuts and F1–F12. Display, Zoom and Input float over the picture without resizing it.").TextSize(12),
			el.Text(navigation).TextSize(12),
		)
	}
	if panel != nil {
		top := float32(52)
		if s.a.titleNavigation {
			top = 8
		}
		if s.desktopKeyRowVisible() {
			top += 44
		}
		pane := sessionPanelSurface("Desktop tools popup").Rounded(12).Absolute().Right(8).Top(top).
			W(el.Dp(min(384, width-16))).MaxH(el.Dp(max(0, height-top-8))).P(12).Gap(8)
		heading := el.Div().Row().NoShrink().H(el.Dp(36)).Gap(6)
		if s.showInfo && s.client != nil && !s.showHelp {
			heading.Child(el.Text("Connection info").TextSize(13).Medium().Grow(), s.copyButton(cx, "desktop-copy-info", "Copy connection information", s.connectionInfoText))
		} else {
			heading.Child(el.Text("Session tools").TextSize(12).Grow())
		}
		pane.Child(heading.Child(s.tool(cx, "desktop-panel-close", "Close session tools", "close", false, func() {
			s.panel, s.showInfo, s.showHelp = "", false, false
		})))
		pane.Child(el.Div().Name("Desktop tools content").MaxH(el.Dp(max(0, height-top-78))).ScrollY().Child(panel))
		return pane
	}
	return nil
}

func (s *sessionView) toggleDesktopMenu() {
	s.hideBar = !s.hideBar
	s.panel, s.showInfo, s.showHelp = "", false, false
	s.screen.focusKeyboard()
}

func (s *sessionView) desktopAction(cx *el.Context, id, label, ic string, selected bool, fn func()) el.Element {
	b := control().ID(id).Name(label).Selected(selected).NoShrink().H(el.Dp(30)).Px(10).Rounded(6).Row().Items(el.Center).Gap(6).CursorPointer().
		Bg(colChromeKey).Hover(func(style *el.Style) { style.Bg(colChromeHi) }).OnClick(fn)
	if selected {
		b.Bg(colAccent)
	}
	if ic != "" {
		b.Child(icon(cx, ic, 16, colOnChrome))
	}
	return b.Child(el.Text(label).TextSize(12).TextColor(colOnChrome))
}

func sessionAction(cx *el.Context, id, label, ic string, selected bool, height, textSize, iconSize float32, fn func()) el.Element {
	b := control().ID(id).Name(label).Selected(selected).NoShrink().H(el.Dp(height)).Px(10).Rounded(height / 2).Row().Gap(6).CursorPointer().
		OnClick(fn).
		Child(el.Text(label).TextSize(textSize))
	if ic != "" {
		b.Child(icon(cx, ic, iconSize, colOnChrome))
	}
	if selected {
		return prominentGlass(b, colChromeHi)
	}
	return clearGlass(b)
}

func (s *sessionView) desktopKeyRowVisible() bool {
	return s.desktopKeys && (!s.hideBar || s.a.unifiedNavigation())
}

func (s *sessionView) toggleDesktopKeys() {
	s.desktopKeys = !s.desktopKeys
	s.focusDock()
}

func (s *sessionView) desktopKeyRow(cx *el.Context) el.Element {
	keys := el.Div().Row().Items(el.Center).Gap(4)
	shortcut := func(id, label string, fn func()) {
		keys.Child(s.desktopAction(cx, "desktop-"+id, label, "", false, func() {
			if s.terminalView == nil {
				s.screen.releaseLatched()
			}
			fn()
			s.focusDock()
		}))
	}
	key := func(id, label string) {
		item, ok := keyboardItemByID(id)
		if ok {
			shortcut(id, label, func() { s.sendDockKey(item.key) })
		}
	}
	key("escape", "Esc")
	if s.terminalView != nil {
		key("tab", "Tab")
		shortcut("paste", "Paste", s.pasteDock)
		for _, sc := range sshShortcuts {
			shortcut(sc.id, sc.name, func() { s.sendDockShortcut(sc) })
		}
	} else if s.conn.Proto == connection.ProtocolMac {
		shortcut("cmd-tab", "Cmd+Tab", func() { s.screen.shortcut(rfb.XKSuperL, rfb.XKTab) })
		shortcut("cmd-space", "Cmd+Space", func() { s.screen.shortcut(rfb.XKSuperL, ' ') })
	} else {
		shortcut("alt-tab", "Alt+Tab", func() { s.screen.shortcut(rfb.XKAltL, rfb.XKTab) })
		shortcut("ctrl-alt-del", "Ctrl+Alt+Del", func() { s.screen.chord(rfb.XKControlL, rfb.XKAltL, rfb.XKDelete) })
	}
	for _, item := range keyboardItems {
		if item.category == "fn" {
			shortcut(item.id, item.label, func() { s.sendDockKey(item.key) })
		}
	}
	return el.Div().Name("Desktop special keys").Row().Items(el.Center).NoShrink().H(el.Dp(44)).Px(8).Bg(colChrome).Child(
		el.Div().Grow().ScrollX().Child(keys),
		s.tool(cx, "desktop-keys-close", "Hide special keys", "close", false, s.toggleDesktopKeys),
	)
}
