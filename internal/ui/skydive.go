package ui

import (
	"context"
	"fmt"
	"image"
	"runtime"
	"strings"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/skydive"
	"github.com/dyike/mirage/internal/store"
)

func skydiveConfig(p store.Preferences) skydive.Config {
	return skydive.Config{Endpoint: p.SkydiveEndpoint, Model: p.SkydiveModel}
}

type skydiveSession struct {
	text            chan string
	draft           string
	focusText       bool
	controlRevision uint64
	marker          image.Point
	points          chan image.Point
	markerRev       int
	marked          bool
	stopControl     context.CancelFunc
	host            string
	cancel          context.CancelFunc
	state           skydive.State
	replies         []skydive.State
	// offset is zero while following the live answer. Pin older answers
	// during playback so an incoming turn cannot jump away from the reader.
	offset  int
	replyID int
	mode    displayMode
	zoom    float32
	pan     f32.Point
	size    image.Point
	crop    image.Rectangle
}

// An audio interruption resets the live transcript, never the displayed
// answer. A new turn starts only when it has actual text to show.
func (v *skydiveSession) update(next skydive.State) {
	if strings.TrimSpace(next.Answer) != "" {
		if strings.TrimSpace(v.state.Answer) == "" {
			v.replyID++
			if v.offset > 0 {
				v.offset++
			}
			v.replies = append(v.replies, next)
			if len(v.replies) > 8 {
				v.replies = v.replies[1:]
				v.offset = min(v.offset, 7)
			}
		} else {
			v.replies[len(v.replies)-1] = next
		}
	}
	v.state = next
}

func (s *sessionView) canSkydive() bool {
	return runtime.GOOS == "linux" && s.a.desktop && !s.connecting && (s.conn.Proto == connection.ProtocolMac || s.conn.Proto == connection.ProtocolVNC)
}

func (s *sessionView) toggleSkydive(text bool) {
	if old := s.skydive; old != nil {
		s.stopSkydive()
		if (old.text != nil) == text {
			return
		}
	}
	if !s.canSkydive() || s.a.sess != s {
		return
	}
	scr := s.screen
	if scr == nil || scr.displayBounds().Empty() {
		s.setNotice("Skydive · Waiting for the first remote frame", true)
		return
	}
	cfg, err := skydiveConfig(s.a.store.PreferencesSnapshot()).Resolve()
	if err != nil {
		s.setNotice(err.Error(), false)
		return
	}
	s.setToolbarHidden(true)
	ctx, cancel := context.WithCancel(context.Background())
	v := &skydiveSession{
		host: cfg.Host(), cancel: cancel, state: skydive.State{Status: "Starting…"},
		mode: scr.viewMode, zoom: scr.zoom, pan: scr.pan,
		size: image.Pt(scr.uiW, scr.uiH), crop: scr.displayBounds(),
	}
	if text {
		v.text = make(chan string, 1)
		v.focusText = true
		cfg.Text = v.text
	}
	v.points = make(chan image.Point, 4)
	cfg.Points = v.points
	cfg.Crop = v.crop
	cfg.Mac = s.conn.Proto == connection.ProtocolMac || s.conn.ShortcutKey() == connection.ShortcutCommand
	s.skydive = v
	if s.resizeTimer != nil {
		s.resizeTimer.Stop()
	}
	scr.cancelTouch()
	scr.viewLocked = true
	scr.transform(scr.viewSize)
	// snapshot owns its pixels. Freeze the crop on the UI thread so the
	// recognizer can never see a neighbouring display or local controls.
	capture := func() image.Image {
		if ctx.Err() != nil {
			return nil
		}
		img, ok := scr.snapshot().(*image.RGBA)
		if !ok || img.Bounds().Size() != v.size {
			return nil
		}
		return img.SubImage(v.crop)
	}
	go func() {
		err := skydive.Run(ctx, cfg, capture, func(state skydive.State) {
			core.Update(func() {
				if s.skydive == v {
					if v.stopControl != nil {
						v.stopControl()
						v.stopControl = nil
					}
					// Restore the local editor after the pointer release and
					// after the reply card has changed its child list.
					if v.text != nil && state.Status == "Text" && !scr.focused {
						v.focusText = true
					}
					v.update(state)
					if state.Step != nil && state.Command != nil && ctx.Err() == nil {
						action, cancelAction := context.WithCancel(state.Step.Context)
						v.stopControl = cancelAction
						s.skydiveControl(action, v, capture, state.Command, state.Step)
					}
				}
			})
		})
		core.Update(func() {
			if s.skydive != v {
				return
			}
			s.stopSkydive()
			if err != nil {
				s.setNotice("Skydive · "+err.Error(), false)
			}
		})
	}()
}

func (s *sessionView) stopSkydive() {
	v := s.skydive
	if v == nil {
		return
	}
	s.skydive = nil
	v.cancel()
	scr := s.screen
	scr.viewLocked = false
	scr.viewMode, scr.zoom, scr.pan = v.mode, v.zoom, v.pan
	scr.transform(scr.viewSize)
	if scr.onCanvas != nil && scr.canvas != v.size && s.a.sess == s {
		s.remoteCanvas(scr.canvas)
	}
}

func (s *sessionView) skydiveButton(cx *el.Context, text bool) el.Element {
	colors := s.a.navigationColors()
	active := s.skydive != nil && (s.skydive.text != nil) == text
	id, glyph, name := "title-skydive", "waveform", "Skydive"
	if text {
		id, glyph, name = "title-skydive-text", "keyboard", "Skydive text"
	}
	label, ink := "Start "+name, colors.ink
	b := control().ID(id).Size(el.Dp(30)).NoShrink().Rounded(8).Center().CursorPointer().OnClick(func() { s.toggleSkydive(text) })
	if active {
		label, ink = "Stop "+name, colWhite
		b.Bg(colAccent)
	} else {
		b.Hover(func(st *el.Style) { st.Bg(colors.selected) })
	}
	return b.Name(label).Selected(active).Child(iconBold(cx, glyph, 19, ink))
}

func (s *sessionView) skydiveCaption(cx *el.Context) el.Element {
	v := s.skydive
	accent := theme.RGB(0x71DED0)
	glyph := "waveform"
	if v.text != nil {
		glyph = "keyboard"
	}
	row := el.Div().Row().Items(el.Center).Gap(8).Child(
		iconBold(cx, glyph, 18, accent),
		el.Text(v.state.Status).TextSize(13).Medium().TextColor(accent),
		kit.Icon(kit.IconLock).Size(13).Color(colChromeDim).Render(cx),
		el.Text("View locked").TextSize(12).TextColor(colChromeDim),
		control().ID("skydive-stop").Name("End Skydive session").Size(el.Dp(26)).Rounded(13).Bg(colChromeHi).Center().CursorPointer().OnClick(s.stopSkydive).
			Child(kit.Icon(kit.IconStop).Color(colWhite).Size(15).Render(cx)),
	)
	card := el.Div().Name("Skydive captions").MaxW(el.Dp(450)).Rounded(17).Bg(colChrome).Border(1, colChromeHi).Px(13).Py(8).Gap(5).Items(el.Center).OnClick(func() {}).Child(row)
	if v.host != "127.0.0.1:8080" {
		card.Child(el.Text(v.host).MaxLines(1).TextColor(colChromeDim).TextSize(11))
	}
	width, height := cx.ViewportSize()
	n := len(v.replies)
	cardWidth := min(450, max(0, width-32))
	if n > 0 || v.text != nil {
		card.W(el.Dp(cardWidth))
	}
	if n > 0 {
		reply := v.replies[n-1-v.offset]
		index := v.replyID - v.offset
		header := el.Div().Row().Items(el.Center).Gap(6)
		header.Child(el.Text(reply.Question).MaxLines(2).TextColor(colChromeDim).TextSize(13).Grow())
		if n > 1 {
			nav := func(id, name, label string, step int) el.Element {
				enabled := v.offset+step >= 0 && v.offset+step < n
				b := control().ID(id).Name(name).Size(el.Dp(26)).Rounded(8).NoShrink().Center().Disabled(!enabled)
				if enabled {
					b.Bg(colChromeHi).CursorPointer().OnClick(func() { v.offset = max(0, min(len(v.replies)-1, v.offset+step)) })
				}
				return b.Child(el.Text(label).TextSize(18).TextColor(colWhite))
			}
			header.Child(nav("sky-prev", "Previous answer", "‹", 1), el.Text(fmt.Sprintf("%d / %d", n-v.offset, n)).TextSize(12).TextColor(colChromeDim), nav("sky-next", "Next answer", "›", -1))
		}
		body := el.Div().ID(fmt.Sprintf("sky-answer-%d", index)).Name("Skydive answer").
			MaxH(el.Dp(max(52, min(168, height-230)))).ScrollY().Pr(12).
			Child(el.Text(reply.Answer).TextSize(15).LineHeight(1.4).TextColor(colWhite))
		card.Child(el.Div().W(el.Dp(max(0, cardWidth-28))).Gap(6).Child(header, body))
	}
	if v.state.Question != "" && strings.TrimSpace(v.state.Answer) == "" {
		card.Child(el.Text(v.state.Question).MaxLines(2).TextColor(accent).TextSize(13))
	}
	if v.text != nil {
		if v.focusText {
			cx.Focus("sky-input")
			v.focusText = false
		}
		submit := func(raw string) {
			q := strings.TrimSpace(raw)
			if s.skydive != v || q == "" || v.state.Status != "Text" {
				return
			}
			select {
			case v.text <- q:
				v.draft = ""
				v.state.Status = "Thinking…"
				v.offset = 0
				v.focusText = true
			default:
			}
		}
		enabled := strings.TrimSpace(v.draft) != "" && v.state.Status == "Text"
		send := control().ID("sky-send").Name("Send to Skydive").Size(el.Dp(30)).NoShrink().Rounded(15).Center().Bg(colChromeHi).Disabled(!enabled)
		ink := colChromeDim
		if enabled {
			ink = colChrome
			send.Bg(accent).CursorPointer().OnClick(func() { submit(v.draft) })
		}
		field := el.Input().ID("sky-input").Name("Skydive request").Bind(&v.draft).MaxLen(512).
			Placeholder("Ask Skydive…").TextSize(14).TextColor(colWhite).Bg(colChromeKey).
			MinH(el.Dp(34)).Border(1, colChromeHi).Rounded(10).Grow().OnSubmit(submit)
		card.Child(el.Div().Row().Items(el.Center).Gap(8).W(el.Dp(max(0, cardWidth-28))).Py(3).
			Child(field, send.Child(kit.Icon(kit.IconArrowUp).Color(ink).Size(19).Render(cx))))
	}
	return el.Div().Absolute().Bottom(18).Left(10).Right(10).Items(el.Center).Child(card)
}

func (s *settings) openSkydive() {
	s.subpage = "skydive"
	s.sky = skydiveConfig(s.prefs)
	s.skyError = ""
}

func (s *settings) saveSkydive() {
	cfg, err := s.sky.Resolve()
	if err != nil {
		s.skyError = err.Error()
		return
	}
	before := s.prefs
	s.prefs.SkydiveEndpoint, s.prefs.SkydiveModel = cfg.Endpoint, cfg.Model
	s.persistNow()
	if s.err != "" {
		s.prefs = before
		s.skyError = s.err
		return
	}
	s.subpage = ""
}

func (s *settings) skydiveSubpage(cx *el.Context) el.Element {
	field := func(id, label, placeholder string, value *string) el.Element {
		return el.Div().Px(18).Py(14).Gap(8).Child(
			el.Text(label).TextSize(15).Medium(),
			el.Input().ID(id).Name(label).Placeholder(placeholder).Bind(value).Bg(colField).TextColor(colInk).Border(0, colField).P(10).Rounded(8),
		)
	}
	service := settingsSection("Realtime connection", "Use a Perch WebSocket endpoint. Leave both fields blank for local Perch. Changes apply to your next session.",
		field("skydive-endpoint", "Endpoint URL", skydive.DefaultEndpoint, &s.sky.Endpoint),
		field("skydive-model", "Model", skydive.DefaultModel, &s.sky.Model))
	sharing := settingsSection("Screen and microphone", "Only connect to a server you trust.",
		el.Div().Px(18).Py(14).Child(el.Text("While Skydive is on, Mirage continuously sends your microphone audio and remote view to "+s.sky.Host()+".").TextSize(14).LineHeight(1.4).TextColor(colInk)))
	actions := el.Div().Gap(10)
	if s.skyError != "" {
		actions.Child(el.Text(s.skyError).TextSize(13).TextColor(colStatusInk).Bg(colStatusBg).P(10).Rounded(8))
	}
	actions.Child(control().Name("Save Skydive settings").ID("skydive-save").H(el.Dp(44)).Rounded(12).Bg(colAccent).Center().CursorPointer().OnClick(s.saveSkydive).Child(el.Text("Save").TextColor(colWhite).TextSize(15).Medium()))
	return s.subpageShell(cx, "Skydive settings", "Skydive", service, sharing, actions)
}
