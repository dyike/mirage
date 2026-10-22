package ui

import (
	"fmt"
	"os"
	"time"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
)

// Connection details live independently of the movable toolbar. Expanding or
// collapsing this local HUD must not dismiss an active software keyboard.
func (s *sessionView) connectionInfo(cx *el.Context) el.Element {
	name, ic := "Show connection information", "info"
	if s.showInfo {
		name, ic = "Hide connection information", "close"
	}
	toggle := control().ID("session-info-toggle").Name(name).Size(el.Dp(48)).Rounded(14).
		Center().Bg(colChrome).Border(1, theme.RGB(0x2E3034)).CursorPointer().Selected(s.showInfo).
		OnClick(func() {
			s.showInfo = !s.showInfo
			s.introDismissed = true
			if s.screen.keyboard {
				s.screen.focusKeyboard()
			}
		}).Child(icon(cx, ic, 22, colOnChrome))
	root := el.Div().Absolute().Left(12).Top(12).Gap(12).Child(toggle)
	if !s.showInfo {
		return root
	}
	// A still desktop may produce no frames. Poll only while details are
	// visible so its actual receive rate can fall to zero without animation.
	cx.Poll(&s.bitrate, time.Second, func() bool { return s.sampleRates(time.Now()) })
	width, height := cx.ViewportSize()
	if s.screen.keyboard {
		height -= s.keyBarHeight()
	}
	stream := "RFB"
	if s.conn.Proto == connection.ProtocolRDP {
		stream = "RDPGFX / CPU"
	}
	if s.screen.video {
		stream = "VideoToolbox (codec pending)"
		if s.media.Video.Codec != "" {
			stream = "VideoToolbox / " + s.media.Video.Codec
		}
		if b := s.media.MaxBitrate; b > 0 {
			stream += fmt.Sprintf(" · up to %.1f Mbit/s", float64(b)/1e6)
		}
	}
	card := el.Div().ID("session-info").Name("Connection information").W(el.Dp(min(300, width-24))).
		MaxH(el.Dp(max(44, height-88))).ScrollY().P(16).Gap(12).Rounded(14).Bg(colChrome).
		Border(1, theme.RGB(0x2E3034)).Shadow(theme.ElevationLg).Child(
		el.Div().Row().Gap(8).Child(
			el.Div().Size(el.Dp(7)).Rounded(4).Bg(theme.RGB(0x4CC27A)),
			el.Text(s.conn.Title()).TextSize(15).Medium().MaxLines(1),
		),
	)
	row := func(label, value string) el.Element {
		return el.Div().Gap(3).Child(
			el.Text(label).TextSize(11).TextColor(colChromeDim),
			el.Text(value).TextSize(13).MaxLines(2),
		)
	}
	if s.conn.Host != "" {
		card.Child(row("Computer", s.conn.Host))
	}
	card.Child(
		el.Div().Grid(2).Gap(12).Child(
			row("Resolution", fmt.Sprintf("%d × %d", s.size.X, s.size.Y)),
			row("Frame rate", fmt.Sprintf("%.0f fps", s.rate)),
		),
		el.Div().Name("Receive bitrate").Gap(3).Child(
			row("Receive bitrate", formatBitrate(s.bitrate)),
			el.Text("Video, audio and RFB · 1 s average").TextSize(11).TextColor(colChromeDim),
		),
		row("Stream", stream),
		s.helpButton(cx),
	)
	if os.Getenv("MIRAGE_DIAGNOSTICS") == "1" {
		if s.client != nil {
			if g, f, ok := s.client.RDPStats(); ok {
				card.Child(el.Div().H(el.Dp(1)).Bg(theme.RGB(0x34363B)),
					row("GFX / codecs", fmt.Sprintf("%#x / %#x", g.Version, g.CodecMask)),
					row("Submitted / presented / ACK queue", fmt.Sprintf("%d / %d / %d", f.Submitted, f.Presented, f.Queued)),
					row("Surface / cache / Progressive", fmt.Sprintf("%.1f / %.1f / %.1f MiB", float64(g.SurfaceBytes)/(1<<20), float64(g.CacheBytes)/(1<<20), float64(g.ProgressiveBytes)/(1<<20))),
					row("Native decoders: hardware / software / unknown", fmt.Sprintf("%d / %d / %d", g.HardwareDecoders, g.SoftwareDecoders, g.UnknownDecoders)),
					row("Retained native buffers", fmt.Sprintf("%d · %.1f MiB; excludes UI and VT pool", g.NativeBuffers, float64(g.NativeBufferBytes)/(1<<20))),
				)
				return root.Child(card)
			}
		}
		d := s.media
		hardware := "Unknown (awaiting decoder query)"
		if !s.screen.video {
			hardware = "Not applicable (RFB)"
		}
		if s.screen.video && d.Video.HardwareKnown {
			hardware = "No — software decoder"
			if d.Video.Hardware {
				hardware = "Yes — confirmed by VideoToolbox"
			}
		}
		card.Child(el.Div().H(el.Dp(1)).Bg(theme.RGB(0x34363B)),
			row("Hardware decode", hardware),
			row("Video frames / packets / bad", fmt.Sprintf("%d / %d / %d", d.VideoUnits, d.VideoPackets, d.VideoBad)),
			row("Media state", d.State),
			row("Audio stream", fmt.Sprintf("%s (port %d)", d.AudioState, d.AudioPort)),
			row("Audio packets / bytes / bad", fmt.Sprintf("%d / %d / %d", d.AudioPackets, d.AudioBytes, d.AudioBad)),
			row("Audio enqueued / completed / dropped", fmt.Sprintf("%d / %d / %d", d.Playback.Enqueued, d.Playback.Completed, d.Playback.Dropped)),
			row("Audio queue", fmt.Sprintf("start=%v, running=%v (known=%v)", d.Playback.StartRequested, d.Playback.Running, d.Playback.RunningKnown)),
		)
		if d.Output.Available {
			card.Child(row("Audio output / volume", fmt.Sprintf("%s / %.0f%%", d.Output.Route, d.Output.Volume*100)), row("Audio session", d.Output.Category+" / "+d.Output.Mode))
		}
		for _, err := range []string{d.Video.Error, d.VideoError, d.AudioError, d.Playback.Error, d.Output.Error} {
			if err != "" {
				card.Child(row("Diagnostic error", err))
			}
		}
	}
	return root.Child(card)
}

func (s *sessionView) choices(title string, options [][2]string, selected string, change func(string)) el.Element {
	columns := len(options)
	if columns == 4 {
		columns = 2
	}
	row := el.Div().Grid(columns).Gap(3).P(3).Rounded(10).Bg(colChromeKey)
	for _, option := range options {
		button := control().ID("display-" + title + "-" + option[0]).H(el.Dp(44)).Rounded(8).Center().CursorPointer().
			Name(option[1]).Selected(selected == option[0]).Disabled(s.next != nil).
			OnClick(func() { change(option[0]) }).Child(el.Text(option[1]).TextSize(14))
		if selected == option[0] {
			button.Bg(colChromeHi)
		}
		row.Child(button)
	}
	return el.Div().Gap(8).Child(el.Text(title).TextSize(12).TextColor(colChromeDim), row)
}

func (s *sessionView) inputPanel(cx *el.Context) el.Element {
	width, height := cx.ViewportSize()
	panel := el.Div().Name("Input mode panel").W(el.Dp(min(320, width-24))).MaxH(el.Dp(height-100)).ScrollY().P(12).Gap(8).
		Rounded(14).Bg(colChrome).Border(1, theme.RGB(0x34363B)).TextColor(colOnChrome).Shadow(theme.ElevationLg).
		Child(el.Text("Input mode").TextSize(16).Bold().P(4))
	for _, option := range []struct {
		mode               pointerMode
		id, name, ic, hint string
	}{
		{modeTrackpad, "tb-trackpad", "Trackpad mode", "trackpad", "One finger moves the pointer; two fingers scroll."},
		{modeTouch, "tb-touch", "Touch mode", "hand", "Tap where you want to click; two fingers pan or scroll."},
	} {
		on := s.screen.mode == option.mode
		button := control().ID(option.id).Name(option.name).Row().MinH(el.Dp(64)).P(12).Gap(12).Rounded(10).
			CursorPointer().Selected(on).OnClick(func() {
			s.screen.setMode(option.mode)
			s.panel = ""
		}).Child(icon(cx, option.ic, 24, colOnChrome),
			el.Div().Grow().Gap(4).Child(el.Text(option.name).TextSize(14).Medium(), el.Text(option.hint).TextSize(12).TextColor(colChromeDim)))
		if on {
			button.Bg(colChromeHi)
		}
		panel.Child(button)
	}
	panel.Child(el.Div().Gap(8).P(4).Child(
		el.Text("Copy and paste keys").TextSize(12).TextColor(colChromeDim),
		s.choices("Shortcut", [][2]string{{connection.ShortcutCommand, "⌘ Command"}, {connection.ShortcutControl, "Ctrl"}}, s.conn.ShortcutKey(), s.changeShortcut),
	))
	panel.Child(el.Div().P(4).Child(s.choices("Input source switch", inputSwitchOptions(s.conn.Proto), s.conn.InputSwitchKey(), s.changeInputSwitch)))
	return panel
}

// changeInputSwitch saves the shortcut for this computer's input source.
func (s *sessionView) changeInputSwitch(key string) {
	if key == s.conn.InputSwitchKey() {
		return
	}
	s.conn.InputSwitch = key
	profile, ok := s.a.store.Get(s.conn.ID)
	if !ok {
		return // an unsaved connection keeps it for this session
	}
	profile.InputSwitch = key
	if _, err := s.a.store.Put(profile); err != nil {
		s.notice = "Couldn't save your input source preference: " + err.Error()
	}
}

// changeShortcut saves which modifier Copy and Paste send.
func (s *sessionView) changeShortcut(key string) {
	if key == s.conn.ShortcutKey() {
		return
	}
	s.conn.Shortcut = key
	profile, ok := s.a.store.Get(s.conn.ID)
	if !ok {
		return // a connection that was never saved keeps it for this session
	}
	profile.Shortcut = key
	if _, err := s.a.store.Put(profile); err != nil {
		s.notice = "Couldn't save your shortcut preference: " + err.Error()
	}
}

func (s *sessionView) zoomPanel(cx *el.Context) el.Element {
	width, height := cx.ViewportSize()
	zoom := s.screen.zoom
	if zoom == 0 {
		zoom = 1
	}
	adjust := func(value float32) {
		s.screen.cancelTouch()
		s.screen.zoom = max(0.5, min(4, value))
		s.screen.transform(s.screen.viewSize)
	}
	button := func(id, name, label string, disabled bool, fn func()) el.Element {
		return control().ID(id).Name(name).H(el.Dp(44)).MinW(el.Dp(44)).Px(12).Rounded(10).Center().
			Bg(colChromeKey).CursorPointer().Disabled(disabled).OnClick(fn).Child(el.Text(label).TextSize(15))
	}
	return el.Div().W(el.Dp(min(340, width-24))).MaxH(el.Dp(height-100)).ScrollY().P(16).Gap(16).
		Rounded(14).Bg(colChrome).Border(1, theme.RGB(0x34363B)).TextColor(colOnChrome).Shadow(theme.ElevationLg).Child(
		el.Text("Zoom").TextSize(16).Bold(),
		s.choices("Scaling", [][2]string{{"0", "Fit"}, {"1", "Fill"}, {"2", "Actual Size"}}, fmt.Sprint(s.screen.viewMode), func(value string) {
			mode := displayFit
			if value == "1" {
				mode = displayFill
			} else if value == "2" {
				mode = displayPixels
			}
			s.screen.setDisplayMode(mode)
		}),
		el.Div().Row().Gap(8).Child(
			button("zoom-out", "Zoom out", "−", zoom <= 0.5, func() { adjust(zoom - 0.25) }),
			el.Div().Grow().Center().Child(el.Text(fmt.Sprintf("%.0f%%", zoom*100)).TextSize(15).Mono()),
			button("zoom-in", "Zoom in", "+", zoom >= 4, func() { adjust(zoom + 0.25) }),
			button("zoom-reset", "Reset zoom", "Reset", zoom == 1, func() { adjust(1) }),
		),
	)
}
