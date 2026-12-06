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
	colors, ok := darkPalette.protoBadge[proto]
	if !ok {
		colors = [2]uint32{0xB4C6E5, 0x273347}
	}
	ink, bg := colors[0], colors[1]
	return el.Div().Name("Session type: "+label).W(el.Dp(62)).H(el.Dp(52)).NoShrink().Rounded(10).Bg(theme.RGB(bg)).TextColor(theme.RGB(ink)).Center().Gap(3).Child(icon(cx, glyph, 20, theme.RGB(ink)), el.Text(label).TextSize(10).Bold())
}

func (a *App) sessionPickerDialog(cx *el.Context) el.Element {
	w, h := cx.ViewportSize()
	sessions := a.allSessions()
	state := &a.sessionWheel
	state.index = max(0, min(len(sessions)-1, state.index))
	panel := el.Div().Name("Session switcher").W(el.Dp(min(440, w-24))).MaxH(el.Dp(h - 24)).P(16).Gap(12).Rounded(20).Bg(colChrome).TextColor(colOnChrome)
	panel.Child(el.Div().Row().Items(el.Center).Child(
		el.Div().Grow().Gap(3).Child(el.Text("Sessions").TextSize(21).Bold(), el.Text(fmt.Sprintf("%d open · Scroll, then tap to switch", len(sessions))).TextSize(12).TextColor(colChromeDim)),
		control().Name("Close session switcher").Size(el.Dp(36)).Rounded(10).Bg(colChromeKey).Center().OnClick(func() { a.sessionPicker = false }).Child(icon(cx, "close", 18, colOnChrome)),
	))
	body := el.Div().MaxH(el.Dp(max(80, h-112))).ScrollY().Gap(12)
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
		wheel := el.Div().Name("Session wheel").H(el.Dp(sessionWheelRow*3)).NoShrink().Rounded(14).Bg(theme.RGB(0x141518)).Decorate(func(gtx core.C, draw func()) {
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
		wheel.Child(el.Div().Name("Session selection band").Absolute().Top(sessionWheelRow).Left(6).Right(6).H(el.Dp(sessionWheelRow)).Rounded(12).Bg(theme.RGB(0x29313E)).Border(1, theme.RGB(0x536B90)))
		for i, s := range sessions {
			title, detail := s.conn.Title(), s.conn.Host
			busy := false
			if s.conn.Proto == connection.ProtocolSSH {
				rawTitle, rawDetail := s.terminalTabDetails()
				title, busy = terminalTabActivity(rawTitle)
				if title == "" {
					title = s.conn.Title()
				}
				detail = rawDetail
				if detail == "" {
					detail = s.conn.Host
				}
			}
			status := "Connected"
			if s.connecting {
				status = "Connecting…"
			}
			if s.sshEnded != "" {
				status = "Disconnected"
			}
			if s == a.sess {
				status += " · Current"
			}
			heading := el.Div().Row().Items(el.Center).Gap(6)
			if busy {
				heading.Child(kit.Spinner().Size(13).Label("").Color(colOnChrome).Render(cx))
			}
			heading.Child(el.Text(title).TextSize(15).Bold().MaxLines(1))
			row := control().ID(fmt.Sprintf("session-wheel-%p", s)).Name("Activate session: "+s.conn.Title()).Selected(i == state.index).Absolute().Left(22).Right(12).Top((float32(i)+1-position)*sessionWheelRow).H(el.Dp(sessionWheelRow)).Row().Items(el.Center).Gap(10).OnClick(func() { a.sessionPicker = false; a.selectSession(s) }).Child(
				sessionProtocolBadge(cx, s.conn.Proto), el.Div().W(el.Dp(0)).Grow().Gap(3).Child(heading, el.Text(detail).TextSize(11).TextColor(colChromeDim).MaxLines(1), el.Text(status).TextSize(10).TextColor(colChromeDim).MaxLines(1)),
			)
			row.DragAccept(func(dx, dy float32) bool { return math.Abs(float64(dy)) > math.Abs(float64(dx)) }).OnDrag(func(e el.DragEvent) {
				e.Y += (float32(i) + 1 - position) * sessionWheelRow
				drag(e)
			})
			if i != state.index {
				row.Opacity(0.45)
			}
			wheel.Child(row)
		}
		wheel.Child(el.Div().Name("Session pointer").Absolute().Left(8).Top(sessionWheelRow).W(el.Dp(12)).H(el.Dp(sessionWheelRow)).Center().Child(icon(cx, "session-pointer", 12, theme.RGB(0x9DBFFF))))
		body.Child(wheel)
	} else {
		body.Child(el.Text("No open sessions").TextSize(14).TextColor(colChromeDim).Py(20))
	}
	saved := a.store.List()
	if len(saved) > 0 {
		label := "Show saved connections"
		glyph := "hide-toolbar-bottom"
		if state.saved {
			label = "Hide saved connections"
			glyph = "hide-toolbar"
		}
		body.Child(control().Name(label).H(el.Dp(40)).NoShrink().Row().Items(el.Center).OnClick(func() { state.saved = !state.saved }).Child(el.Text(fmt.Sprintf("Saved connections · %d", len(saved))).TextSize(12).TextColor(colChromeDim).Grow(), icon(cx, glyph, 16, colChromeDim)))
		if state.saved {
			for _, c := range saved {
				body.Child(control().Name("Open connection: "+c.Title()).P(10).Rounded(10).Bg(colChromeKey).Row().Items(el.Center).Gap(10).OnClick(func() {
					a.sessionPicker = false
					if c.Proto == connection.ProtocolSSH {
						host := c
						a.sshNewTab = true
						a.sshNewTabHost = &host
						a.loadSSHSessionDetails()
					} else {
						a.openOrSelectSession(c)
					}
				}).Child(sessionProtocolBadge(cx, c.Proto), el.Div().W(el.Dp(0)).Grow().Gap(4).Child(el.Text(c.Title()).TextSize(14).Medium().MaxLines(1), el.Text(c.Host).TextSize(11).TextColor(colChromeDim).MaxLines(1))))
			}
		}
	}
	return panel.Child(body)
}
