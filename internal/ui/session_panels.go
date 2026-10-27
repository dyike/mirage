package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
)

const (
	sessionPanelWidth     = 300
	sessionPanelMaxHeight = 360
)

func sessionPanelSurface(name string) *el.DivEl {
	return el.Div().Name(name).Rounded(12).Bg(colChrome).Border(1, theme.RGB(0x34363B)).
		TextColor(colOnChrome).Shadow(theme.ElevationLg)
}

func (s *sessionView) toolPanel(cx *el.Context, name, title string) *el.DivEl {
	width, _ := cx.ViewportSize()
	return sessionPanelSurface(name).W(el.Dp(min(sessionPanelWidth, width-24))).
		MaxH(el.Dp(s.panelHeight(cx))).ScrollY().P(12).Gap(10).
		Child(el.Text(title).TextSize(14).Bold())
}

func (s *sessionView) copyButton(cx *el.Context, id, name string, text func() string) *el.DivEl {
	label := "Copy"
	if s.copied == id {
		label = "Copied"
		cx.AfterEnabled(id, s.copyRevision, 1500*time.Millisecond, func() {
			if s.copied == id {
				s.copied = ""
			}
		})
	}
	return control().ID(id).Name(name).Size(el.Dp(sessionControlSize)).NoShrink().Rounded(7).Bg(colChromeKey).
		TextColor(colOnChrome).Center().CursorPointer().OnClick(func() {
		value := text()
		el.WriteClipboard(value)
		// Refocusing the canvas must not sync diagnostic text back to
		// the remote clipboard as if it were ordinary copied content.
		s.screen.lastClip = value
		s.copied, s.copyRevision = id, s.copyRevision+1
	}).Child(el.Text(label).TextSize(11))
}

// Copy a snapshot at click time, including diagnostics that do not fit on the
// card. Do not serialize the profile or session: they contain credentials.
func (s *sessionView) connectionInfoText() string {
	var text strings.Builder
	details := s.connectionDetails(s.client.ConnectionStats())
	fmt.Fprintf(&text, "Mirage connection information\nComputer: %s\nProtocol: %s\nTransport: %s\nEncoding: %s\nEnd-to-end picture latency: %s\nNetwork RTT (diagnostic only): %s\nQuality: %s\nVideo profile: %s\nResolution: %d × %d\nOutput frame rate: %.0f fps\nReceive: %s\n",
		s.conn.Host, details.protocol, details.transport, details.encoding, details.pictureLatency, details.networkRTT, s.conn.Quality, s.conn.VideoPresetKey(), s.size.X, s.size.Y, s.rate, formatBitrate(s.bitrate))
	if s.inputKnown {
		fmt.Fprintf(&text, "Video input frame rate: %.0f fps\n", s.inputRate)
	}
	if s.notice != "" {
		fmt.Fprintf(&text, "Message: %s\n", s.notice)
	}
	if data, err := json.MarshalIndent(s.media, "", "  "); err == nil {
		fmt.Fprintf(&text, "Media diagnostics:\n%s\n", data)
	}
	if s.layout != nil {
		if data, err := json.MarshalIndent(s.layout, "", "  "); err == nil {
			fmt.Fprintf(&text, "Remote displays:\n%s\n", data)
		}
	}
	return text.String()
}

// Information shares the toolbar's drag and collapse controls, so no fixed
// launcher is left covering a corner of the remote screen.
func (s *sessionView) informationButton(cx *el.Context) el.Element {
	name, ic := "Show connection information", "info"
	if s.showInfo {
		name, ic = "Hide connection information", "close"
	}
	return s.tool(cx, "session-info-toggle", name, ic, s.showInfo, func() {
		s.showInfo = !s.showInfo
		s.panel, s.showHelp, s.introDismissed = "", false, true
		if s.screen.keyboard {
			s.screen.focusKeyboard()
		}
	})
}

func (s *sessionView) connectionInfo(cx *el.Context, bar toolbarBox) el.Element {
	if !s.showInfo || bar.collapsed || s.panel != "" || s.showHelp || s.barDrag.active {
		return nil
	}
	// A still desktop may produce no frames. Poll only while details are
	// visible so its actual receive rate can fall to zero without animation.
	s.sampleConnectionStats(time.Now())
	cx.Poll(&s.bitrate, time.Second, func() bool {
		changed := s.sampleRates(time.Now())
		statsChanged := s.sampleConnectionStats(time.Now())
		return changed || statsChanged || s.conn.Proto == connection.ProtocolRDP
	})
	at, size := s.informationGeometry(cx, bar)
	if size.X <= 0 || size.Y <= 0 {
		return nil
	}
	details := s.connectionDetails(s.infoStats)
	encoding := func(size float32) *el.DivEl {
		return el.Div().Name("Stream encoding").Child(el.Text(details.encoding).TextSize(size).Medium().MaxLines(1))
	}
	if size.Y < 80 {
		// Encoding is the first line even when only a compact summary fits.
		summary := el.Div().Grow().W(el.Dp(0)).MaxH(el.Dp(size.Y - 4)).ScrollY().Child(encoding(11))
		if size.Y >= 40 {
			summary.Child(el.Div().Row().Gap(6).Child(
				el.Text(fmt.Sprintf("%d × %d · %.0f out fps", s.size.X, s.size.Y, s.rate)).Grow().TextSize(11).MaxLines(1),
				el.Div().Name("Receive bitrate").NoShrink().Child(el.Text(formatBitrate(s.bitrate)).TextSize(11).MaxLines(1)),
			))
		}
		// Even a landscape viewport with its keyboard open can scroll to
		// the remaining details rather than losing these fields entirely.
		summary.Child(
			el.Div().Name("Connection protocol").Child(el.Text("Protocol · "+details.protocol).TextSize(11)),
			el.Div().Name("Connection transport").Child(el.Text(details.transport).TextSize(11)),
			el.Div().Name("Picture latency").Child(el.Text("Picture delay · "+details.pictureLatency).TextSize(11)),
			el.Text("Complete path to display is not measured").TextSize(11).TextColor(colChromeDim),
			el.Div().Name("Connection FPS").Child(el.Text("FPS · "+s.frameRateDescription()).TextSize(11)),
		)
		card := el.Div().ID("session-info").Name("Connection information").W(el.Dp(size.X)).MaxH(el.Dp(size.Y)).
			Row().Items(el.Center).Gap(6).Px(8).Py(2).Rounded(8).Bg(colChrome).Child(summary)
		if size.Y >= 48 {
			card.Child(s.copyButton(cx, "session-copy-info", "Copy connection information", s.connectionInfoText))
		}
		return el.Div().Absolute().Left(at.X).Top(at.Y).Child(card)
	}
	card := sessionPanelSurface("Connection information").ID("session-info").W(el.Dp(size.X)).
		MaxH(el.Dp(size.Y)).ScrollY().P(12).Gap(8).Child(
		el.Div().Row().Gap(6).Child(
			el.Div().Grow().W(el.Dp(0)).Gap(2).Child(el.Text("Encoding").TextSize(11).TextColor(colChromeDim), encoding(12)),
			s.copyButton(cx, "session-copy-info", "Copy connection information", s.connectionInfoText),
		),
	)
	row := func(label, value string) el.Element {
		return el.Div().Row().Gap(8).Child(
			el.Div().W(el.Dp(76)).NoShrink().Child(el.Text(label).TextSize(11).TextColor(colChromeDim)),
			el.Text(value).Grow().TextSize(12).MaxLines(2),
		)
	}
	// Keep these live metrics ahead of optional decoder/audio diagnostics so
	// a phone can show connection essentials without scrolling.
	card.Child(
		el.Div().Name("Connection protocol").Child(row("Protocol", details.protocol)),
		el.Div().Name("Connection transport").Child(row("Transport", details.transport)),
		el.Div().Name("Receive bitrate").Child(row("Receive", formatBitrate(s.bitrate))),
		el.Div().Name("Picture latency").Child(row("Picture delay", details.pictureLatency)),
		el.Div().Name("Connection FPS").Child(row("Video FPS", s.frameRateDescription())),
		row("Resolution", fmt.Sprintf("%d × %d", s.size.X, s.size.Y)),
		el.Text("End-to-end display latency: not measured\nFPS: decoder input / UI output\nReceive: all streams · 1 s average").TextSize(11).TextColor(colChromeDim),
	)
	if s.client != nil {
		if sound, ok := s.client.RDPAudioStatus(); ok {
			card.Child(el.Div().Name("RDP audio status").Child(row("Audio", rdpAudioDescription(sound))))
		}
		if graphics, _, ok := s.client.RDPStats(); ok {
			if graphics.Video.Backend != "" {
				card.Child(row("Video decoder", graphics.Video.Backend))
			}
			if graphics.Video.Name != "" {
				card.Child(row("Decoder", graphics.Video.Name))
			}
			if graphics.AVCUnavailable != "" {
				card.Child(row("H.264 unavailable", graphics.AVCUnavailable))
			}
		}
	}
	if s.conn.Proto == connection.ProtocolMac {
		card.Child(el.Div().Name("Mac audio status").Child(row("Audio", macAudioDescription(s.media))))
		if s.media.Output.Available {
			card.Child(row("Audio output", audioOutputDescription(s.media.Output)))
		}
	}
	if s.conn.Host != "" {
		card.Child(row("Computer", s.conn.Host))
	}
	if s.notice != "" {
		card.Child(el.Div().Row().Gap(6).Child(
			el.Text(s.notice).Grow().W(el.Dp(0)).TextSize(12).TextColor(colChromeDim),
			s.copyButton(cx, "info-copy-message", "Copy session message", func() string { return s.notice }),
		))
	}
	if details.videoActive {
		if b := s.media.MaxBitrate; b > 0 {
			card.Child(row("Bitrate limit", fmt.Sprintf("%.1f Mbit/s", float64(b)/1e6)))
		}
		hardware := "Unknown (awaiting decoder query)"
		if s.media.Video.HardwareKnown {
			hardware = "No — software decoder"
			if s.media.Video.Hardware {
				hardware = "Yes — confirmed by " + details.backend
			}
		}
		card.Child(row("Hardware decode", hardware))
		if s.media.Video.Name != "" {
			card.Child(row("Decoder", s.media.Video.Name))
		}
		if v := s.media.Video.Conversion; v != "" {
			card.Child(row("Conversion", v))
			card.Child(row("Pixel output", fmt.Sprintf("%.1f ms", s.media.Video.OutputTimeMS)))
			if s.media.Video.ConversionTimeMS > 0 {
				card.Child(row("YUV convert", fmt.Sprintf("%.1f ms", s.media.Video.ConversionTimeMS)))
			}
		}
	}
	if os.Getenv("MIRAGE_DIAGNOSTICS") == "1" {
		card.Child(el.Div().Name("Network RTT diagnostic").Child(row("Network only", details.networkRTT)))
		rdpStats := false
		if s.client != nil {
			if g, f, ok := s.client.RDPStats(); ok {
				rdpStats = true
				card.Child(el.Div().H(el.Dp(1)).Bg(theme.RGB(0x34363B)),
					row("GFX / codecs", fmt.Sprintf("%#x / %#x", g.Version, g.CodecMask)),
					row("Submitted / presented / ACK queue", fmt.Sprintf("%d / %d / %d", f.Submitted, f.Presented, f.Queued)),
					row("Surface / cache / Progressive", fmt.Sprintf("%.1f / %.1f / %.1f MiB", float64(g.SurfaceBytes)/(1<<20), float64(g.CacheBytes)/(1<<20), float64(g.ProgressiveBytes)/(1<<20))),
					row("Native decoders: hardware / software / unknown", fmt.Sprintf("%d / %d / %d", g.HardwareDecoders, g.SoftwareDecoders, g.UnknownDecoders)),
					row("Retained native buffers", fmt.Sprintf("%d · %.1f MiB; excludes UI and VT pool", g.NativeBuffers, float64(g.NativeBufferBytes)/(1<<20))),
				)
			}
		}
		if !rdpStats {
			d := s.media
			card.Child(el.Div().H(el.Dp(1)).Bg(theme.RGB(0x34363B)),
				row("Video frames / packets / bad", fmt.Sprintf("%d / %d / %d", d.VideoUnits, d.VideoPackets, d.VideoBad)),
				row("Media state", d.State),
				row("Audio stream", fmt.Sprintf("%s (port %d)", d.AudioState, d.AudioPort)),
				row("Audio packets / bytes / bad", fmt.Sprintf("%d / %d / %d", d.AudioPackets, d.AudioBytes, d.AudioBad)),
				row("Audio enqueued / completed / dropped", fmt.Sprintf("%d / %d / %d", d.Playback.Enqueued, d.Playback.Completed, d.Playback.Dropped)),
				row("Audio queue", fmt.Sprintf("start=%v, running=%v (known=%v)", d.Playback.StartRequested, d.Playback.Running, d.Playback.RunningKnown)),
			)
			if d.Output.Available {
				card.Child(row("Audio output", audioOutputDescription(d.Output)), row("Audio session", d.Output.Category+" / "+d.Output.Mode))
			}
			for _, err := range []string{d.Video.Error, d.VideoError, d.AudioError, d.Playback.Error, d.Output.Error} {
				if err != "" {
					card.Child(row("Diagnostic error", err))
				}
			}
		}
	}
	return el.Div().Absolute().Left(at.X).Top(at.Y).Child(card)
}

// Messages use the same free regions as connection details. Keep their dismiss
// button fixed while long errors scroll, and defer them while another panel is
// open instead of stacking several opaque cards over the remote desktop.
func (s *sessionView) sessionNotice(cx *el.Context, bar toolbarBox) el.Element {
	if s.notice == "" || s.showInfo || s.showHelp || s.panel != "" {
		return nil
	}
	at, size := s.informationGeometry(cx, bar)
	if size.Y < 48 {
		return nil
	}
	return el.Div().Absolute().Left(at.X).Top(at.Y).Child(
		el.Div().Name("Session message").W(el.Dp(size.X)).MaxH(el.Dp(min(96, size.Y))).Row().P(2).Gap(4).Rounded(10).Bg(colChrome).Child(
			el.Div().Grow().MaxH(el.Dp(min(92, size.Y-4))).ScrollY().P(6).Child(el.Text(s.notice).TextSize(12)),
			s.copyButton(cx, "session-copy-message", "Copy session message", func() string { return s.notice }),
			control().NoShrink().Size(el.Dp(sessionControlSize)).Center().CursorPointer().Name("Dismiss session message").OnClick(func() { s.notice = "" }).Child(icon(cx, "close", 18, colOnChrome)),
		),
	)
}

// Give details enough room on phones as well as tablets. Choose space beside
// or below a docked toolbar so neither panel covers the other's controls.
func (s *sessionView) informationGeometry(cx *el.Context, bar toolbarBox) (f32.Point, f32.Point) {
	space := s.toolbarSpace(cx)
	left, top, right, bottom := float32(12), float32(12), space.X+12, space.Y+12
	maxHeight := min(float32(264), max(24, space.Y*0.6))
	type region struct{ left, top, right, bottom float32 }
	// Consider the free regions around the toolbar, with no reserved corner.
	bases := []region{{left, top, right, bottom}}
	var candidates []region
	for _, base := range bases {
		if bar.at.X < base.right && bar.at.X+bar.size.X > base.left && bar.at.Y < base.bottom && bar.at.Y+bar.size.Y > base.top {
			candidates = append(candidates,
				region{base.left, base.top, min(base.right, bar.at.X-12), base.bottom},
				region{max(base.left, bar.at.X+bar.size.X+12), base.top, base.right, base.bottom},
				region{base.left, base.top, base.right, min(base.bottom, bar.at.Y-12)},
				region{base.left, max(base.top, bar.at.Y+bar.size.Y+12), base.right, base.bottom},
			)
		} else {
			candidates = append(candidates, base)
		}
	}
	bestAt, bestSize, area, distance := f32.Point{}, f32.Point{}, float32(-1), float32(0)
	for _, candidate := range candidates {
		maxWidth := min(float32(sessionPanelWidth), space.X)
		w, h := min(maxWidth, candidate.right-candidate.left), min(maxHeight, candidate.bottom-candidate.top)
		at := f32.Pt(max(candidate.left, min(bar.at.X, candidate.right-w)), max(candidate.top, min(bar.at.Y, candidate.bottom-h)))
		delta := at.Sub(bar.at)
		d := delta.X*delta.X + delta.Y*delta.Y
		if w >= 80 && h >= 22 && (w*h > area || w*h == area && d < distance) {
			bestAt, bestSize, area, distance = at, f32.Pt(w, h), w*h, d
		}
	}
	return bestAt, bestSize
}

func (s *sessionView) choices(title string, options [][2]string, selected string, change func(string)) el.Element {
	columns := len(options)
	if columns == 4 {
		columns = 2
	}
	row := el.Div().Grid(columns).Gap(6)
	for _, option := range options {
		button := choiceControl(selected == option[0], true).ID("display-" + title + "-" + option[0]).H(el.Dp(sessionControlSize)).Rounded(8).Center().CursorPointer().
			Name(option[1]).Disabled(s.next != nil).
			OnClick(func() { change(option[0]) }).Child(el.Text(option[1]).TextSize(12))
		row.Child(button)
	}
	return el.Div().Gap(6).Child(el.Text(title).TextSize(11).TextColor(colChromeDim), row)
}

func (s *sessionView) inputPanel(cx *el.Context) el.Element {
	panel := s.toolPanel(cx, "Input mode panel", "Input mode")
	for _, option := range []struct {
		mode               pointerMode
		id, name, ic, hint string
	}{
		{modeTrackpad, "tb-trackpad", "Trackpad mode", "trackpad", "Move pointer; two fingers scroll."},
		{modeTouch, "tb-touch", "Touch mode", "hand", "Tap to click; two fingers pan or scroll."},
	} {
		on := s.screen.mode == option.mode
		_, ink, captionInk := choiceColors(on, true)
		button := choiceControl(on, true).ID(option.id).Name(option.name).Row().MinH(el.Dp(44)).P(4).Gap(8).Rounded(8).
			CursorPointer().OnClick(func() {
			s.screen.setMode(option.mode)
			s.panel = ""
		}).Child(icon(cx, option.ic, 20, ink),
			el.Div().Grow().Gap(2).Child(el.Text(option.name).TextSize(12).Medium(), el.Text(option.hint).TextSize(11).TextColor(captionInk)))
		panel.Child(button)
	}
	panel.Child(s.choices("Copy and paste keys", [][2]string{{connection.ShortcutCommand, "⌘ Command"}, {connection.ShortcutControl, "Ctrl"}}, s.conn.ShortcutKey(), s.changeShortcut))
	panel.Child(s.choices("Input source switch", inputSwitchOptions(s.conn.Proto), s.conn.InputSwitchKey(), s.changeInputSwitch))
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
		return control().ID(id).Name(name).H(el.Dp(sessionControlSize)).MinW(el.Dp(sessionControlSize)).Px(10).Rounded(8).Center().
			Bg(colChromeKey).CursorPointer().Disabled(disabled).OnClick(fn).Child(el.Text(label).TextSize(12))
	}
	return s.toolPanel(cx, "Zoom panel", "Zoom").Child(
		s.choices("Scaling", [][2]string{{"0", "Fit"}, {"1", "Fill"}, {"2", "Actual Size"}}, fmt.Sprint(s.screen.viewMode), func(value string) {
			mode := displayFit
			if value == "1" {
				mode = displayFill
			} else if value == "2" {
				mode = displayPixels
			}
			s.screen.setDisplayMode(mode)
		}),
		el.Div().Row().Gap(6).Child(
			button("zoom-out", "Zoom out", "−", zoom <= 0.5, func() { adjust(zoom - 0.25) }),
			el.Div().Grow().Center().Child(el.Text(fmt.Sprintf("%.0f%%", zoom*100)).TextSize(14).Mono()),
			button("zoom-in", "Zoom in", "+", zoom >= 4, func() { adjust(zoom + 0.25) }),
			button("zoom-reset", "Reset zoom", "Reset", zoom == 1, func() { adjust(1) }),
		),
	)
}

// Popovers share the same usable space as the toolbar and information card.
func (s *sessionView) panelHeight(cx *el.Context) float32 {
	_, height := cx.ViewportSize()
	return max(0, min(sessionPanelMaxHeight, height-100, s.toolbarSpace(cx).Y))
}
