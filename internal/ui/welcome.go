package ui

import (
	"math"
	"time"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage"
	"github.com/dyike/mirage/internal/connection"
)

func (a *App) finishWelcome() {
	a.welcome = false
	a.tour = welcomeTour{}
	prefs := a.store.Preferences()
	if prefs.WelcomeSeen {
		return
	}
	prefs.WelcomeSeen = true
	if err := a.store.SetPreferences(prefs); err != nil {
		a.status = "Couldn't save welcome preference: " + err.Error()
	}
}

func (a *App) welcomeNearby() {
	a.finishWelcome()
	a.lib.query = ""
	a.lib.section = "nearby"
	a.lib.setSidebarCollapsed(false)
	if a.lib.shell != nil {
		a.lib.shell.SetCollapsed(false)
	}
	a.scan()
}

type welcomeTour struct {
	page      int
	start     time.Time
	dragX     float32
	direction int
}

var welcomeSlides = [...]struct{ title, detail string }{
	{"Your desktop, anywhere", "Control a Mac, Windows PC or Linux desktop from this device."},
	{"Resume SSH sessions", "Reconnect to a persistent session and keep working in the same terminal."},
	{"Find computers nearby", "Look for computers on the same network without typing an IP address."},
}

func (t *welcomeTour) step(delta int) {
	t.direction = delta
	t.page = (t.page + delta + len(welcomeSlides)) % len(welcomeSlides)
	t.start = time.Time{}
}

func (t *welcomeTour) drag(e el.DragEvent) {
	switch e.Kind {
	case el.DragStart:
		t.dragX = e.X
	case el.DragEnd:
		if e.Canceled {
			return
		}
		if dx := e.X - t.dragX; dx < -36 {
			t.step(1)
		} else if dx > 36 {
			t.step(-1)
		}
	}
}

func (t *welcomeTour) render(cx *el.Context, w, artH float32, compact bool) el.Element {
	now := cx.Now()
	if t.start.IsZero() {
		t.start = now
	}
	seconds := max(0, float32(now.Sub(t.start).Seconds()))
	if el.ReducedMotion() {
		seconds = 3
	} else if seconds < 2.7 {
		cx.Animating()
	}
	slide := welcomeSlides[t.page]
	title, body, gap := float32(26), float32(15), float32(10)
	if compact || w < 340 {
		title, body, gap = 20, 13, 5
	}
	hero := el.Div().Name("Feature preview").W(el.Dp(w)).Center().Gap(gap).
		DragAccept(func(x, y float32) bool { return math.Abs(float64(x)) > math.Abs(float64(y)) }).OnDrag(t.drag).
		Child(t.illustration(cx, w, artH, seconds),
			el.Text(slide.title).TextSize(title).Bold().TextAlign(el.Center),
			el.Div().H(el.Dp(body*3.9)).MaxW(el.Dp(364)).Center().Child(
				el.Text(slide.detail).TextSize(body).LineHeight(1.28).TextAlign(el.Center).TextColor(colMuted)))
	arrow := func(name, glyph string, delta int) el.Element {
		return control().Name(name).Size(el.Dp(44)).Rounded(22).Center().CursorPointer().
			Hover(func(s *el.Style) { s.Bg(colField) }).OnClick(func() { t.step(delta) }).Child(iconBold(cx, glyph, 19, colMuted))
	}
	dots := el.Div().Row().Items(el.Center).Gap(6).Px(8)
	for i := range welcomeSlides {
		width, fill := float32(7), colLine
		if i == t.page {
			width, fill = 22, colAccent
		}
		dots.Child(el.Div().W(el.Dp(width)).H(el.Dp(7)).Rounded(4).Bg(fill))
	}
	return el.Div().Center().Child(hero, el.Div().Row().Items(el.Center).Child(
		arrow("Previous feature", "hide-toolbar-left", -1), dots, arrow("Next feature", "hide-toolbar-right", 1)))
}

// Focused controls inside a scroll view receive arrows before global shortcuts.
func (t *welcomeTour) onKey(e el.KeyEvent) bool {
	if e.State != el.KeyPress || e.Modifiers != 0 {
		return false
	}
	switch key.Name(e.Name) {
	case key.NameLeftArrow:
		t.step(-1)
	case key.NameRightArrow:
		t.step(1)
	default:
		return false
	}
	return true
}

func (a *App) welcomePage(cx *el.Context) el.Element {
	cx.Shortcut("esc", a.finishWelcome)
	cx.Shortcut("left", func() { a.tour.step(-1) })
	cx.Shortcut("right", func() { a.tour.step(1) })
	w, h := cx.ViewportSize()
	w, h = w-a.safeLeft-a.safeRight, h-a.safeTop-a.safeBottom
	wide := w >= 760 && w >= h || w >= 560 && h < 580
	compact := h < 680 || w < 360
	pad, gap := float32(20), float32(20)
	if compact {
		pad, gap = 10, 10
	}
	width := max(1, min(440, w-2*pad))
	if wide {
		width = min(940, w-2*pad)
	} else if w >= 600 && h >= 900 {
		width = min(600, w-2*pad)
		gap = 32
	}
	brand := el.Div().Row().Items(el.Center).Gap(9).Child(
		kit.Image(mirage.AppIcon(), "Mirage").Size(32, 32).Rounded(8).Render(cx),
		el.Text("Mirage").TextSize(19).Bold().Grow(),
		control().Name("Skip for Now").H(el.Dp(44)).Px(8).Rounded(12).Center().CursorPointer().Hover(func(s *el.Style) { s.Bg(colField) }).
			OnClick(a.finishWelcome).Child(el.Text("Skip for Now").TextSize(14).Medium().TextColor(colMuted)))
	tourW, actionsW := width, width
	if wide {
		actionsW = min(400, width*.46)
		tourW = width - actionsW - gap
	}
	space := h - 490
	if compact {
		space = h - 405
	}
	artH := min(tourW*.68, max(104, space))
	if wide {
		artH = min(tourW*.65, max(84, h-242))
	}
	tour := a.tour.render(cx, tourW, artH, compact)
	actions := a.welcomeActions(cx, actionsW, wide, compact)
	body := el.Div().Gap(gap)
	if wide {
		body.Row().Items(el.Center)
	}
	body.Child(tour, actions)
	content := el.Div().OnKey(func(e el.KeyEvent) bool {
		if e.Name == string(key.NameEscape) && e.State == el.KeyPress {
			a.finishWelcome()
			return true
		}
		return a.tour.onKey(e)
	}).W(el.Dp(width)).Gap(gap).Child(brand, body)
	return el.Div().Grow().Bg(colEditor).TextColor(colInk).Pt(a.safeTop).Pb(a.safeBottom).Pl(a.safeLeft).Pr(a.safeRight).Child(
		el.Div().Name("Welcome page").Grow().H(el.Dp(0)).ScrollY().Child(el.Div().MinH(el.Dp(h)).Py(pad).Center().Child(content)))
}

func (a *App) welcomeActions(cx *el.Context, w float32, wide, compact bool) el.Element {
	columns := 2
	if wide && !compact {
		columns = 1
	}
	rowH, badgeSize, pad, gap := float32(72), float32(36), float32(12), float32(10)
	if compact || w < 330 {
		rowH, badgeSize, pad, gap = 58, 30, 8, 8
	}
	choices := el.Div().Grid(columns).Gap(gap)
	for _, item := range []struct{ proto, title, description, glyph string }{
		{connection.ProtocolMac, "Mac", "Screen Sharing", "os-mac"},
		{connection.ProtocolRDP, "Windows", "RDP", "os-windows"},
		{connection.ProtocolVNC, "Linux", "VNC", "os-linux"},
		{connection.ProtocolSSH, "SSH", "Terminal", "terminal"},
	} {
		badge := protoBadge[item.proto]
		text := el.Div().W(el.Dp(0)).Grow().Gap(3).Child(el.Text(item.title).TextSize(15).Medium())
		if columns == 2 && w < 350 && item.proto == connection.ProtocolMac {
			item.description = "Sharing"
		}
		text.Child(el.Text(item.description).TextSize(12).TextColor(colMuted).MaxLines(1))
		button := control().Name(item.title).Row().Items(el.Center).Gap(gap).Px(pad).H(el.Dp(rowH)).Rounded(16).Bg(colSurface).CursorPointer().
			Hover(func(style *el.Style) { style.Bg(colField) }).Active(func(style *el.Style) { style.Bg(colDivider) }).
			OnClick(func() {
				a.finishWelcome()
				a.openEditor(a.connectionDefaults(connection.Profile{}, item.proto))
			}).Child(
			el.Div().Size(el.Dp(badgeSize)).NoShrink().Rounded(11).Center().Bg(theme.RGB(badge[1])).Child(icon(cx, item.glyph, badgeSize*.57, theme.RGB(badge[0]))), text)
		if columns == 1 {
			button.Child(icon(cx, "hide-toolbar-right", 16, colMuted))
		}
		choices.Child(button)
	}
	actions := el.Div().W(el.Dp(w)).Gap(gap)
	if wide && !compact {
		actions.Child(el.Text("Connect to a computer").TextSize(21).Bold().Pb(6))
	}
	return actions.Child(choices,
		primaryButton(control().Name("Find Nearby Computers").Row().Items(el.Center).Center().Gap(9).H(el.Dp(50)).Rounded(16)).CursorPointer().OnClick(a.welcomeNearby).Child(icon(cx, "nearby", 20, colWhite), el.Text("Find Nearby Computers").TextSize(16).Medium()))
}
