package ui

import (
	"fmt"
	"image"
	"runtime"
	"strings"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/nativefield"
)

// editor adds or edits a connection in a modal sheet. Remembered passwords
// go to the platform vault, never to the connection profile.
type editor struct {
	a               *App
	c               connection.Profile
	password        string
	clip            *kit.SwitchView
	adaptive        *kit.SwitchView // Mac/VNC: match remote resolution to this window
	sound           *kit.SwitchView // RDP: play the PC's audio here
	remember        *kit.SwitchView
	err             string
	fieldScroll     focusedFieldScroll
	inputSwitchEdit inputSwitchEditor
	sheetDismissing bool
}

func (a *App) connectionDefaults(c connection.Profile, proto string) connection.Profile {
	prefs := a.store.PreferencesSnapshot()
	c.Proto, c.Quality, c.Clip = proto, prefs.Quality, prefs.Clipboard
	c.VideoPreset = prefs.VideoPreset
	if c.Quality == "" {
		c.Quality = connection.QualityAuto
	}
	return c
}

func newEditor(a *App, c connection.Profile) *editor {
	if c.Proto == "" {
		c = a.connectionDefaults(c, connection.ProtocolMac)
	}
	if c.ID == "" {
		c.AdaptiveDisplay = c.SupportsAdaptiveDisplay()
	}
	return &editor{a: a, c: c, clip: kit.Switch("", c.Clip).Color(colOnline).FocusRing(false), adaptive: kit.Switch("", c.AdaptiveDisplay).Color(colOnline).FocusRing(false), sound: kit.Switch("", !c.NoAudio).Color(colOnline).FocusRing(false), remember: kit.Switch("", c.Remember).Color(colOnline).FocusRing(false)}
}

func (e *editor) Render(cx *el.Context) el.Element {
	width, height := cx.ViewportSize()
	title := "New Connection"
	if e.c.ID != "" {
		title = "Edit Connection"
	}
	header := el.Div().Row().Items(el.Center).H(el.Dp(54)).NoShrink().Px(8).Child(
		control().ID("ed-cancel").H(el.Dp(44)).Px(8).Rounded(10).Center().TextColor(colAccent).CursorPointer().Name("Cancel").
			OnClick(e.a.closeEditor).Child(el.Text("Cancel").TextSize(16)),
		el.Div().Grow().Center().Child(el.Text(title).TextSize(16).Bold().MaxLines(1)),
		control().ID("ed-save").H(el.Dp(44)).Px(8).Rounded(10).Center().TextColor(colAccent).CursorPointer().Name("Save").
			OnClick(func() { e.save(false) }).Child(el.Text("Save Only").TextSize(15).Medium()),
	)
	body := el.Div().ID("editor-body").Name("Connection form").H(el.Dp(0)).Grow().ScrollY().Pl(20 + e.a.safeLeft).Pr(20 + e.a.safeRight).Pt(18).Pb(20).Gap(18)
	var fields []editorField
	field := func(label, hint string, value *string, password bool) el.Element {
		row := e.field(cx, label, hint, value, password)
		fields = append(fields, editorField{id: "ed-" + label, row: row})
		return row
	}
	body.Child(e.protocols(cx), e.group("Computer", field("Name", "Optional name", &e.c.Name, false),
		field("Host", e.hostHint(), &e.c.Host, false)))
	login := []el.Element{}
	{
		hint := "Mac account name"
		if e.c.Proto == connection.ProtocolVNC {
			hint = "Optional; required for account authentication"
		}
		if e.c.Proto == connection.ProtocolSSH {
			hint = "SSH username"
		}
		if e.c.Proto == connection.ProtocolRDP {
			hint = "Windows username or email"
		}
		login = append(login, field("Username", hint, &e.c.User, false))
	}
	passwordHint := "Not saved"
	if e.remember.Value() {
		passwordHint = "Save securely on this device"
		if e.c.Remember {
			passwordHint = "Leave blank to keep saved password"
		}
	}
	if e.c.Proto == connection.ProtocolSSH {
		login = append(login, e.sshAuthentication())
		switch e.c.SSHAuthMethod() {
		case connection.SSHAuthPrivateKey:
			login = append(login, field("Private key file", "Absolute path to a private key", &e.c.SSHKeyFile, false))
			passwordHint = "Private key passphrase (if encrypted)"
		case connection.SSHAuthKerberos:
			configRow := e.kerberosConfiguration(cx)
			fields = append(fields, editorField{id: "ed-krb5-config", row: configRow})
			login = append(login, field("Principal", "user@EXAMPLE.COM", &e.c.KerberosPrincipal, false), field("Service host", "Optional; defaults to SSH hostname", &e.c.KerberosHost, false), configRow)
			passwordHint = "Kerberos password to obtain a ticket"
		}
	}
	login = append(login, field("Password", passwordHint, &e.password, true))
	if e.a.vault != nil {
		login = append(login, e.row("Remember password", e.remember.Render(cx)))
	}
	body.Child(e.group("Sign In", login...))
	if e.c.Proto == connection.ProtocolSSH {
		sessionRows := []el.Element{e.sshSessionMode()}
		if e.c.SSHKeepSession {
			sessionRows = append(sessionRows, field("Session name", "Same name reconnects to the same terminal", &e.c.SSHSession, false), el.Text("Installs a small Mirage helper in ~/.mirage on Mac/Linux; no tmux or root required. Disconnecting keeps programs running for up to 24 hours. End the remote session to stop its programs.").TextSize(12).TextColor(colMuted).Px(16).Pb(12))
		}
		body.Child(e.group("Session", sessionRows...))
	}
	if e.c.Proto == connection.ProtocolVNC {
		body.Child(el.Text("Classic VNC authentication uses only a password (first 8 characters). Username is used when the server supports account authentication. Sessions may be unencrypted; use a trusted network or VPN.").
			TextSize(12).TextColor(colMuted).Px(4).LineHeight(1.5))
	}
	if e.c.Proto != connection.ProtocolSSH {
		rows := []el.Element{e.quality()}
		if e.c.Proto == connection.ProtocolMac && e.c.Quality == connection.QualityAuto {
			rows = append(rows, el.Div().P(16).Child(videoPresetPicker("ed-video-", e.c.VideoPreset, false, false, func(value string) { e.c.VideoPreset = value })))
		}
		rows = append(rows, e.row("Share clipboard", e.clip.Render(cx)))
		if e.c.SupportsAdaptiveDisplay() {
			rows = append(rows, e.row("Adaptive resolution", e.adaptive.Render(cx)))
			if e.c.Proto == connection.ProtocolMac {
				rows = append(rows, el.Text("Match this window using a virtual display when supported by the Mac.").TextSize(12).TextColor(colMuted).Px(16).Pb(12))
			}
		}
		if e.c.Proto == connection.ProtocolRDP || e.c.Proto == connection.ProtocolVNC {
			rows = append(rows, e.row("Play sound", e.sound.Render(cx)))
		}
		if e.c.Proto == connection.ProtocolRDP {
			rows = append(rows, el.Div().P(16).Child(rdpScalePicker("ed-rdp-scale-", e.c.RDPScale, false, false, func(value uint32) { e.c.RDPScale = value })))
		}
		body.Child(e.group("Display", rows...))
	}
	if picker := e.tunnelPicker(); picker != nil {
		body.Child(e.group("Network", picker))
	}
	if e.c.Proto != connection.ProtocolSSH {
		body.Child(e.group("Keyboard", e.inputSwitch(cx)))
	}
	if e.c.Proto == connection.ProtocolMac {
		body.Child(e.group("Microphone button",
			field("Voice shortcut", "e.g. Right Option or Ctrl+Shift+V", &e.c.VoiceShortcut, false),
			el.Text("Enter the shortcut configured for voice input on the Mac. Each tap sends it once. The input method uses the Mac’s selected microphone. Leave blank to share this device’s microphone where supported.").TextSize(12).TextColor(colMuted).Px(16).Pb(12)))
	}
	if e.inputSwitchEdit.field != nil {
		fields = append(fields, editorField{id: "ed-input-switch-custom-text", row: e.inputSwitchEdit.field})
	}
	body.Child(e.group("Organization", field("Group", "Optional, e.g. Home", &e.c.Group, false)))
	body.Decorate(func(gtx core.C, draw func()) {
		e.fieldScroll.reveal(cx, gtx, "editor-body", body, fields)
		draw()
	})
	if e.err != "" {
		body.Child(el.Div().P(12).Rounded(10).Bg(colStatusBg).TextColor(colStatusInk).Child(el.Text(e.err).TextSize(13).Medium()))
	}
	connectAfterSave := e.a.sess == nil || e.a.sess.conn.Proto == connection.ProtocolSSH && e.c.Proto == connection.ProtocolSSH
	saveLabel := "Save & Connect"
	if !connectAfterSave {
		saveLabel = "Save connection"
	}
	footer := el.Div().NoShrink().Pl(20 + e.a.safeLeft).Pr(20 + e.a.safeRight).Pt(12).Pb(16 + e.a.safeBottom).Child(
		primaryButton(el.Div().ID("ed-connect").H(el.Dp(48)).Rounded(14).Center()).
			CursorPointer().Name(saveLabel).FocusStyle(noFocusOutline).OnClick(func() { e.save(connectAfterSave) }).
			Child(el.Text(saveLabel).TextSize(15).Medium()),
	)
	compact := e.a.isPhoneLayout(width, height)
	w, h, radius := min(640, width-40), min(860, height-48), float32(26)
	if compact {
		w, h, radius = width, max(240, height-(e.a.safeTop+14)), 26
	}
	topHandle := el.Div().NoShrink().Child(
		el.Div().Pt(10).Pb(4).Center().Child(el.Div().W(el.Dp(36)).H(el.Dp(5)).Rounded(3).Bg(colLine)),
		header,
	)
	dismissY := max(h, 320)
	sheet := el.Div().ID("connection-editor").Name("Connection editor").W(el.Dp(w)).H(el.Dp(h)).Bg(colEditor).TextColor(colInk).
		Draggable(el.DragOptions{
			Axis:      el.DragVertical,
			Bounds:    &el.DragBounds{MinY: 0, MaxY: dismissY},
			Snap:      []el.DragPoint{{Y: 0}, {Y: dismissY}},
			Elastic:   0.08,
			Momentum:  true,
			Animation: el.Spring(380, 34),
			OnRelease: func(target el.DragPoint) {
				if target.Y > 0 {
					e.sheetDismissing = true
				}
			},
		})
	if e.sheetDismissing {
		cx.After(e, 200*time.Millisecond, e.a.closeEditor)
	}
	if compact {
		sheet.RoundedCorners(radius, radius, 0, 0)
	} else {
		sheet.Rounded(radius).Shadow(theme.ElevationLg)
		if activeDarkTheme {
			sheet.Border(1, colDivider)
		}
	}
	sheet.Child(topHandle, el.Div().H(el.Dp(1)).NoShrink().Bg(colDivider), body, el.Div().H(el.Dp(1)).NoShrink().Bg(colDivider), footer)
	if compact {
		return el.Div().W(el.Dp(width)).H(el.Dp(height)).Child(
			control().Name("Dismiss editor").Grow().OnClick(e.a.closeEditor),
			sheet,
		)
	}
	return sheet
}

type editorField struct {
	id  string
	row el.Element
}

type focusedFieldScroll struct {
	focusedField string
	bodySize     image.Point
}

func (e *focusedFieldScroll) reveal(cx *el.Context, gtx core.C, scrollID string, body el.Element, fields []editorField) {
	if !gtx.Enabled() {
		return
	}
	focused := ""
	for _, field := range fields {
		if !cx.Focused(field.id) && !nativefield.Focused(field.id) {
			continue
		}
		focused = field.id
		if focused == e.focusedField && e.bodySize == gtx.Constraints.Max {
			break // keep ordinary, user-initiated scrolling under their control
		}
		if bounds, ok := el.ElementBounds(body, field.row); ok {
			offset, _, _ := cx.ScrollState(scrollID)
			px := cx.PixelScale()
			top, bottom := float32(bounds.Min.Y)/px-8, float32(bounds.Max.Y)/px+8
			view := float32(gtx.Constraints.Max.Y) / px
			wanted := offset
			if bottom > offset+view {
				wanted = bottom - view
			}
			if top < wanted {
				wanted = top
			}
			if wanted != offset {
				// Apply before paintScroll draws/culls its children. Waiting
				// until the next frame lets Gio drop an offscreen focused
				// editor and send a spurious keyboard-close request.
				cx.ScrollTo(scrollID, max(0, wanted))
			}
		}
		break
	}
	e.focusedField, e.bodySize = focused, gtx.Constraints.Max
}

func (e *editor) hostHint() string {
	switch e.c.Proto {
	case connection.ProtocolSSH:
		return "server.local:22"
	case connection.ProtocolVNC:
		return "10.0.0.12:5901"
	case connection.ProtocolRDP:
		return "pc.local"
	}
	return "mac.local"
}

func (e *editor) protocols(cx *el.Context) el.Element {
	seg := el.Div().Grid(4).Gap(8)
	for _, p := range []struct{ id, label, sub, ic string }{
		{connection.ProtocolMac, "Mac", "Sharing", "os-mac"},
		{connection.ProtocolVNC, "VNC", "Desktop", "monitor"},
		{connection.ProtocolRDP, "Windows", "RDP", "os-windows"},
		{connection.ProtocolSSH, "SSH", "Terminal", "terminal"},
	} {
		on := e.c.Proto == p.id
		fill, border, ink, captionInk := nativeSelectionColors(on, false)
		b := control().Selected(on).ID("proto-" + p.id).MinH(el.Dp(76)).Py(10).Px(6).Rounded(14).Center().Gap(4).Name(p.label).TextColor(ink)
		if on {
			b.Bg(fill).Border(1.5, border)
		} else {
			b.Bg(colSurface).Hover(func(s *el.Style) { s.Bg(colField) })
			if activeDarkTheme {
				b.Border(1, colDivider)
			}
		}
		b.CursorPointer().OnClick(func() { e.c.Proto = p.id })
		seg.Child(b.Child(
			icon(cx, p.ic, 19, ink),
			el.Text(p.label).TextSize(14).Medium(),
			el.Text(p.sub).TextSize(12).TextColor(captionInk),
		))
	}
	return seg
}

func (e *editor) group(title string, rows ...el.Element) el.Element {
	return formGroup(title, rows...)
}

func (e *editor) row(label string, value el.Element) el.Element {
	return formRow(label, value)
}

func (e *editor) field(cx *el.Context, label, hint string, v *string, password bool) el.Element {
	in := el.Input().Grow().TextSize(15).H(el.Dp(42)).Px(10).Border(0, colSurface).Bg(colSurface).FocusStyle(noFocusOutline)
	if password {
		in.Password()
	}
	id := "ed-" + label
	row := el.Div().Row().Items(el.Center).MinH(el.Dp(50)).Px(16).Gap(8).ID("ed-row-" + label)
	// A touch on the label can still turn into a scroll.
	if e.a.desktop || runtime.GOOS == "android" {
		row.FocusOnPress(id)
	} else {
		row.OnClick(func() { cx.Focus(id) })
	}
	return row.Child(
		el.Text(label).TextSize(15).TextColor(colInk).W(el.Dp(96)).NoShrink(), e.a.localField(cx, id, v, in, nativefield.Style{Label: label, Hint: hint, Password: password, ScrollableForm: true, Size: 15, Padding: 10}, nil))
}

func (e *editor) quality() el.Element {
	seg := segmentedTrack()
	selected := qualitySelection(e.c.Proto, e.c.Quality)
	for _, q := range qualityOptions(e.c.Proto) {
		id, label := q[0], q[1]
		on := selected == id
		b := segmentControl(on).ID("q-" + id).Name(label).
			OnClick(func() { e.c.Quality = id }).Child(el.Text(label).TextSize(13).Medium())
		seg.Child(b)
	}
	return e.row("Quality", seg)
}

func (e *editor) inputSwitch(cx *el.Context) el.Element {
	shortcutSeg := segmentedTrack()
	for _, opt := range []struct{ id, label string }{
		{connection.ShortcutCommand, "⌘ Command"},
		{connection.ShortcutControl, "Ctrl"},
	} {
		opt := opt
		shortcutSeg.Child(segmentControl(e.c.ShortcutKey() == opt.id).ID("ed-shortcut-" + opt.id).Name("Copy and paste " + opt.label).
			OnClick(func() { e.c.Shortcut = opt.id }).Child(el.Text(opt.label).TextSize(13).Medium().MaxLines(1)))
	}
	return el.Div().P(16).Gap(12).Child(
		el.Div().Row().Items(el.Center).Gap(8).Child(
			el.Text("Copy & Paste").TextSize(15).Grow(),
			shortcutSeg,
		),
		el.Div().H(el.Dp(1)).Bg(colDivider),
		inputSwitchPicker(e.a, cx, "ed-input-switch-", e.c.Proto, e.c.InputSwitchKey(), &e.inputSwitchEdit, false, false, func(value string) { e.c.InputSwitch = value }),
		el.Text("Saved for this computer. Tap 中/英 in the keyboard to switch.").TextSize(12).TextColor(colMuted).LineHeight(1.4),
	)
}

func (e *editor) save(connect bool) {
	if e.inputSwitchEdit.open {
		key, err := connection.ParseInputSwitchShortcut(e.inputSwitchEdit.text)
		if err != nil {
			e.inputSwitchEdit.err, e.err = err.Error(), err.Error()
			return
		}
		e.c.InputSwitch = key
	}
	if e.c.Proto == connection.ProtocolMac {
		e.c.VoiceShortcut = strings.TrimSpace(e.c.VoiceShortcut)
		if e.c.VoiceShortcut != "" {
			key, err := connection.ParseInputSwitchShortcut(e.c.VoiceShortcut)
			if err != nil {
				e.err = "Voice shortcut: " + err.Error()
				return
			}
			e.c.VoiceShortcut = inputSwitchLabel(connection.ProtocolMac, key)
		}
	}
	e.c.Host = strings.TrimSpace(e.c.Host)
	e.c.Name = strings.TrimSpace(e.c.Name)
	e.c.User = strings.TrimSpace(e.c.User)
	e.c.Group = strings.TrimSpace(e.c.Group)
	e.c.SSHKeyFile = strings.TrimSpace(e.c.SSHKeyFile)
	if e.c.Proto == connection.ProtocolSSH {
		e.c.SSHAuth = e.c.SSHAuthMethod()
		e.c.SSHSession = strings.TrimSpace(e.c.SSHSession)
		if err := e.validateSSHAuthentication(); err != nil {
			e.err = err.Error()
			return
		}
	}
	e.c.Clip = e.clip.Value()
	e.c.AdaptiveDisplay = e.adaptive.Value()
	e.c.NoAudio = !e.sound.Value()
	e.c.InputSwitch = e.c.InputSwitchKey()
	switch {
	case e.c.Proto == connection.ProtocolSSH && e.c.User == "":
		e.err = "Enter your SSH username."
		return
	case e.c.Host == "":
		e.err = "Enter a hostname or IP address."
		return
	case e.c.Proto == connection.ProtocolMac && e.c.User == "":
		e.err = "Enter your Mac account name to use Screen Sharing."
		return
	}
	if old, ok := e.a.store.Get(e.c.ID); ok {
		if old.Host != e.c.Host {
			e.c.SSHHostKey = ""
		}
		if old.Host != e.c.Host || old.Proto != e.c.Proto {
			e.c.VNCFingerprint = ""
		}
	}
	remember := e.a.vault != nil && e.remember.Value()
	if remember && e.password == "" && !e.c.Remember {
		e.err = "Enter a password to save on this device."
		return
	}
	if e.c.ID == "" {
		e.c.ID = connection.NewID()
	}
	if remember && e.password != "" {
		if err := e.a.vault.Set(e.c.ID, e.password); err != nil {
			e.err = err.Error()
			return
		}
	} else if !remember && e.c.Remember && e.a.vault != nil {
		if err := e.a.vault.Delete(e.c.ID); err != nil {
			e.err = err.Error()
			return
		}
	}
	e.c.Remember = remember
	c, err := e.a.store.Put(e.c)
	if err != nil {
		e.err = "Couldn't save this connection: " + err.Error()
		return
	}
	e.a.closeEditor()
	if connect {
		if e.password == "" && (c.Remember || c.Proto == connection.ProtocolSSH && c.SSHAuthMethod() == connection.SSHAuthKerberos) {
			e.a.connect(c)
		} else {
			e.a.dial(c, e.password)
		}
	}
}

// prompt asks for the password of a saved connection before connecting.
type prompt struct {
	a        *App
	c        connection.Profile
	password string
	focused  bool
	err      string
	remember *kit.SwitchView
}

// saveUsername updates only the VNC account, preserving the current profile's
// identity pin and options. A stale prompt cannot change another destination.
func (p *prompt) saveUsername() error {
	if p.c.Proto != connection.ProtocolVNC || p.c.ID == "" || p.a.store == nil {
		return nil
	}
	saved, ok := p.a.store.Get(p.c.ID)
	if !ok || saved.Host != p.c.Host || saved.Proto != p.c.Proto {
		return fmt.Errorf("The saved connection changed. Cancel and connect again.")
	}
	if saved.User == p.c.User {
		return nil
	}
	saved.User = p.c.User
	updated, err := p.a.store.Put(saved)
	if err != nil {
		return err
	}
	p.c = updated
	return nil
}

func (p *prompt) savePassword() error {
	if p.a.vault == nil || p.c.ID == "" {
		return nil
	}
	remember := p.c.Remember
	if p.remember != nil {
		remember = p.remember.Value()
	}
	if remember {
		if err := p.a.vault.Set(p.c.ID, p.password); err != nil {
			return err
		}
	} else if p.c.Remember {
		if err := p.a.vault.Delete(p.c.ID); err != nil {
			return err
		}
	}
	if remember != p.c.Remember {
		c := p.c
		c.Remember = remember
		saved, err := p.a.store.Put(c)
		if err != nil {
			return err
		}
		p.c = saved
	}
	return nil
}

func (p *prompt) Render(cx *el.Context) el.Element {
	if p.remember == nil && p.a.vault != nil && p.c.ID != "" {
		p.remember = kit.Switch("Remember password", p.c.Remember).Color(colOnline).FocusRing(false)
	}
	if !p.focused {
		cx.Focus("pw")
		p.focused = true
	}
	go1 := func() {
		if p.a.prompt != p {
			return
		}
		if err := p.saveUsername(); err != nil {
			p.err = err.Error()
			return
		}
		if err := p.savePassword(); err != nil {
			p.err = err.Error()
			return
		}
		p.a.prompt = nil
		p.a.dial(p.c, p.password)
	}
	passwordLabel, passwordHint := "Password", "Enter your password"
	if p.c.Proto == connection.ProtocolSSH && p.c.SSHAuthMethod() == connection.SSHAuthPrivateKey {
		passwordLabel, passwordHint = "Private key passphrase", "Leave blank for an unencrypted key"
	}
	if p.c.Proto == connection.ProtocolSSH && p.c.SSHAuthMethod() == connection.SSHAuthKerberos {
		passwordLabel, passwordHint = "Kerberos password", "Password for "+p.c.KerberosPrincipal
	}
	who := p.c.Host
	if p.c.User != "" {
		who = p.c.User + " @ " + p.c.Host
	}
	width, height := cx.ViewportSize()
	form := el.Div().W(el.Dp(min(400, width-32))).MaxH(el.Dp(height-32)).ScrollY().P(24).Gap(18).Rounded(16).Bg(colSurface).TextColor(colInk).Shadow(theme.ElevationLg).Child(
		el.Text("Connect to "+p.c.Title()).TextSize(18).Bold(),
		el.Text(who).TextSize(13).Mono().TextColor(colMuted),
	)
	if p.c.Proto == connection.ProtocolVNC {
		form.Child(el.Div().Gap(8).Child(
			el.Text("Username").TextSize(13).Medium().TextColor(colMuted),
			p.a.localField(cx, "pw-user", &p.c.User, el.Input().Mono().TextSize(16).
				H(el.Dp(44)).Px(14).Rounded(12).Bg(colField).Border(0, colField).
				FocusStyle(noFocusOutline),
				nativefield.Style{Label: "Username", Hint: "VNC server account (optional)", Mono: true, Size: 16, Padding: 14, Background: colField}, nil),
		))
		form.Child(el.Text("Use the account configured on the VNC server. Your Linux login works only if the server uses system-account authentication.").TextSize(12).TextColor(colMuted))
	}
	form.Child(
		el.Div().Gap(8).Child(
			el.Text(passwordLabel).TextSize(13).Medium().TextColor(colMuted),
			p.a.localField(cx, "pw", &p.password, el.Input().Password().Mono().TextSize(16).
				H(el.Dp(44)).Px(14).Rounded(12).Bg(colField).Border(0, colField).
				FocusStyle(noFocusOutline).
				OnSubmit(func(password string) { p.password = password; go1() }), nativefield.Style{Label: passwordLabel, Hint: passwordHint, Password: true, Mono: true, Size: 16, Padding: 14, Background: colField}, go1),
		),
	)
	if p.remember != nil {
		form.Child(p.remember.Render(cx))
	}
	if p.err != "" {
		form.Child(el.Text(p.err).TextSize(13).TextColor(theme.RGB(0xB3261E)))
	}
	return form.Child(
		el.Div().Row().Gap(10).Justify(el.End).Child(
			secondaryButton(el.Div().ID("pw-cancel").H(el.Dp(44)).MinW(el.Dp(80)).Px(18).Rounded(12).Center()).CursorPointer().Name("Cancel").
				FocusStyle(noFocusOutline).OnClick(func() { p.a.prompt = nil }).Child(el.Text("Cancel").TextSize(15)),
			primaryButton(el.Div().ID("pw-connect").H(el.Dp(44)).MinW(el.Dp(90)).Px(18).Rounded(12).Center()).
				CursorPointer().Name("Connect").
				FocusStyle(noFocusOutline).OnClick(go1).Child(el.Text("Connect").TextSize(15).Medium()),
		),
	)
}
