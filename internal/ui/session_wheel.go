package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/motion"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/connection"
)

const sessionWheelRow = float32(76)

type sessionWheelState struct {
	index         int
	scroll, dragY float32
	dragIndex     int
	saved         bool
	position      motion.Value
}

func (a *App) openSessionPicker() {
	a.sessionPicker = true
	a.sessionWheel = sessionWheelState{index: max(0, slices.Index(a.allSessions(), a.sess))}
	a.sessionWheel.position.Set(float32(a.sessionWheel.index))
}

func (a *App) stepSessionWheel(delta int) {
	a.setSessionWheelIndex(a.sessionWheel.index + delta)
}

// Feedback follows selection changes, not every finger movement or edge hit.
func (a *App) setSessionWheelIndex(index int) {
	index = max(0, min(len(a.allSessions())-1, index))
	if index == a.sessionWheel.index {
		return
	}
	a.sessionWheel.index = index
	if !a.desktop && a.haptic != nil {
		a.haptic()
	}
}

func sessionProtocolBadge(cx *el.Context, proto string) el.Element {
	label, glyph := strings.ToUpper(proto), protoIcon(proto)
	if proto == connection.ProtocolMac {
		label = "MAC"
	}
	colors, ok := protoBadge[proto]
	if !ok {
		if activeDarkTheme {
			colors = [2]uint32{0xB4C6E5, 0x273347}
		} else {
			colors = [2]uint32{0x1F4F99, 0xE2EAF6}
		}
	}
	ink, bg := theme.RGB(colors[0]), theme.RGB(colors[1])
	return el.Div().Name("Session type: "+label).Size(el.Dp(44)).NoShrink().Rounded(12).Bg(bg).TextColor(ink).Center().
		Child(icon(cx, glyph, 20, ink))
}

func (a *App) sessionPickerDialog(cx *el.Context) el.Element {
	w, h := cx.ViewportSize()
	sessions := a.allSessions()
	state := &a.sessionWheel
	state.index = max(0, min(len(sessions)-1, state.index))

	panel := el.Div().Name("Session switcher").W(el.Dp(min(420, w-24))).MaxH(el.Dp(h - 32)).
		P(18).Gap(14).Rounded(26).Bg(colEditor).TextColor(colInk).Shadow(theme.ElevationLg)
	if activeDarkTheme {
		panel.Border(1, colDivider)
	}

	subtitle := fmt.Sprintf("%d active", len(sessions))
	closeBtn := regularGlass(control().Name("Close session switcher").Size(el.Dp(40)).NoShrink().Rounded(20)).
		Center().CursorPointer().OnClick(func() { a.sessionPicker = false }).
		Child(iconBold(cx, "close", 18, colInk))
	panel.Child(el.Div().Row().Items(el.Center).Gap(10).Child(
		el.Div().Grow().Gap(2).Child(
			el.Text("Sessions").TextSize(20).Bold().TextColor(colInk),
			el.Text(subtitle).TextSize(12.5).TextColor(colMuted),
		),
		closeBtn,
	))

	body := el.Div().MaxH(el.Dp(max(80, h-136))).ScrollY().Scrollbars(el.ScrollbarHidden).Gap(12)
	if len(sessions) > 0 {
		position := state.position.To(cx, float32(state.index), motion.Tween(150*time.Millisecond, motion.EaseOut))
		drag := func(e el.DragEvent) {
			switch e.Kind {
			case el.DragStart:
				state.dragY = e.Y
				state.dragIndex = state.index
			case el.DragMove:
				a.setSessionWheelIndex(state.dragIndex + int(math.Round(float64((state.dragY-e.Y)/sessionWheelRow))))
			case el.DragEnd:
				if e.Canceled {
					state.index = state.dragIndex
				}
			}
		}
		wheel := el.Div().Name("Session wheel").H(el.Dp(sessionWheelRow*3)).NoShrink().Rounded(20).Bg(colSurface).Decorate(func(gtx core.C, draw func()) {
			area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
			defer area.Pop()
			draw()
		}).OnScroll(el.ScrollRange{}, el.ScrollRange{Min: -10000, Max: 10000}, func(e el.ScrollEvent) {
			state.scroll += e.Y
			steps := int(state.scroll / 36)
			if steps != 0 {
				a.stepSessionWheel(steps)
				state.scroll -= float32(steps) * 36
			}
		}).DragAccept(func(dx, dy float32) bool { return math.Abs(float64(dy)) > math.Abs(float64(dx)) }).OnDrag(drag)
		if activeDarkTheme {
			wheel.Border(1, colDivider)
		}

		bandBg := colEditor
		if activeDarkTheme {
			bandBg = colField
		}
		wheel.Child(el.Div().Name("Session selection band").Absolute().Top(sessionWheelRow+4).Left(8).Right(8).H(el.Dp(sessionWheelRow-8)).Rounded(14).Bg(bandBg))
		for i, s := range sessions {
			title, detail := s.conn.Title(), s.conn.Host
			busy := false
			agentIcon := ""
			if s.conn.Proto == connection.ProtocolSSH {
				rawTitle, rawDetail := s.terminalTabDetails()
				title, busy = terminalTabActivity(rawTitle)
				if !busy && !s.connecting && s.sshEnded == "" {
					agentIcon = s.sessionAgentIcon(rawTitle)
				}
				if title == "" {
					title = s.conn.Title()
				}
				detail = rawDetail
				if detail == "" {
					detail = s.conn.Host
				}
			}
			status, dotCol := "Connected", a.sessionColor(s)
			if s.connecting {
				status, dotCol = "Connecting…", colAccent
			}
			if s.sshEnded != "" {
				status, dotCol = "Disconnected", colOffline
			}
			if s == a.sess {
				status += " · Current"
			}
			heading := el.Div().Row().Items(el.Center).Gap(6)
			if busy {
				heading.Child(kit.Spinner().Size(13).Label("").Color(colAccent).Render(cx))
			} else if agentIcon != "" {
				heading.Child(icon(cx, agentIcon, 14, programIconColor(agentIcon, colInk, true, activeDarkTheme)))
			}
			heading.Child(el.Text(title).TextSize(15).Medium().TextColor(colInk).MaxLines(1))
			statusRow := el.Div().Row().Items(el.Center).Gap(5).Child(
				el.Div().Size(el.Dp(6)).NoShrink().Rounded(3).Bg(dotCol),
				el.Text(status).TextSize(11).TextColor(colMuted).MaxLines(1),
			)
			row := control().ID(fmt.Sprintf("session-wheel-%p", s)).Name("Activate session: "+s.conn.Title()).Selected(i == state.index).
				Absolute().Left(22).Right(14).Top((float32(i)+1-position)*sessionWheelRow).H(el.Dp(sessionWheelRow)).
				Row().Items(el.Center).Gap(12).CursorPointer().OnClick(func() { a.sessionPicker = false; a.selectSession(s) }).Child(
				sessionProtocolBadge(cx, s.conn.Proto),
				el.Div().W(el.Dp(0)).Grow().Gap(2).Child(
					heading,
					el.Text(detail).TextSize(12).TextColor(colMuted).MaxLines(1),
					statusRow,
				),
			)
			row.DragAccept(func(dx, dy float32) bool { return math.Abs(float64(dy)) > math.Abs(float64(dx)) }).OnDrag(func(e el.DragEvent) {
				e.Y += (float32(i) + 1 - position) * sessionWheelRow
				drag(e)
			})
			if i != state.index {
				row.Opacity(0.42)
			}
			wheel.Child(row)
		}
		pointerCol := a.sessionColor(sessions[state.index])
		wheel.Child(el.Div().Name("Session pointer").Absolute().Left(13).Top(sessionWheelRow).W(el.Dp(4)).H(el.Dp(sessionWheelRow)).Center().
			Child(el.Div().W(el.Dp(3)).H(el.Dp(24)).Rounded(1.5).Bg(pointerCol)))
		body.Child(wheel)
	} else {
		empty := el.Div().Rounded(20).Bg(colSurface).Py(28).Center().Child(
			el.Text("No open sessions").TextSize(14).TextColor(colMuted),
		)
		if activeDarkTheme {
			empty.Border(1, colDivider)
		}
		body.Child(empty)
	}

	saved := a.store.List()
	if len(saved) > 0 {
		label := "Show saved connections"
		glyph := "hide-toolbar-bottom"
		if state.saved {
			label = "Hide saved connections"
			glyph = "hide-toolbar"
		}
		savedCard := el.Div().Rounded(20).Bg(colSurface)
		if activeDarkTheme {
			savedCard.Border(1, colDivider)
		}
		savedCard.Child(control().Name(label).H(el.Dp(46)).Px(16).NoShrink().Row().Items(el.Center).CursorPointer().
			OnClick(func() { state.saved = !state.saved }).Child(
			el.Text(fmt.Sprintf("Saved · %d", len(saved))).TextSize(14).Medium().TextColor(colInk).Grow(),
			icon(cx, glyph, 15, colMuted),
		))
		if state.saved {
			for _, c := range saved {
				c := c
				savedCard.Child(
					el.Div().H(el.Dp(1)).Ml(16).Bg(colDivider),
					control().Name("Open connection: "+c.Title()).Px(14).Py(10).Row().Items(el.Center).Gap(12).CursorPointer().OnClick(func() {
						a.sessionPicker = false
						if c.Proto == connection.ProtocolSSH {
							host := c
							a.sshNewTab = true
							a.sshNewTabHost = &host
							a.loadSSHSessionDetails()
						} else {
							a.openOrSelectSession(c)
						}
					}).Child(
						sessionProtocolBadge(cx, c.Proto),
						el.Div().W(el.Dp(0)).Grow().Gap(2).Child(
							el.Text(c.Title()).TextSize(14.5).Medium().TextColor(colInk).MaxLines(1),
							el.Text(c.Host).TextSize(12).TextColor(colMuted).MaxLines(1),
						),
						icon(cx, "hide-toolbar-right", 14, colMuted),
					),
				)
			}
		}
		body.Child(savedCard)
	}
	return panel.Child(body)
}
