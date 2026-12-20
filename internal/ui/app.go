package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"net"
	"os"
	"runtime"
	"time"

	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/mobilebackground"
	"github.com/dyike/mirage/internal/session"
	"github.com/dyike/mirage/internal/store"
	"github.com/dyike/mirage/pkg/clip"
	"github.com/dyike/mirage/pkg/credentials"
	"github.com/dyike/mirage/pkg/discovery"
	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"github.com/dyike/mirage/pkg/protocol/tunnel"
)

var black = color.NRGBA{A: 255}

// app routes between the library and a session, and owns the dialogs.
type App struct {
	welcome                bool
	tour                   welcomeTour
	hardwareKeyboard       func() bool
	unobscuredCanvas       func() image.Point
	sessions               []*sessionView
	sessionPicker          bool
	titleSwitcherOpen      bool
	titleSwitcherQuery     string
	titleSwitcherFocus     bool
	sessionWheel           sessionWheelState
	pagerDragStartX        float32
	pagerDragging          bool
	pagerVisibleUntil      time.Time
	pagerRevealRev         uint64
	idleParkPoll           time.Time
	sshRevealTab           bool
	tabViewportWidth       float32
	sshTabs                []*sessionView
	sshTabSequence         uint64
	sshNewTab              bool
	sshNewTabHost          *connection.Profile
	sshSessionBrowser      sshSessionBrowser
	sshKeyboard            sshKeyboardState
	desktop                bool // native desktop chrome; independent of window width
	externalTitlebar       bool
	titleNavigation        bool // navigation toggles are hosted by the window title bar
	store                  *store.Store
	lib                    *library
	editor                 *editor
	prompt                 *prompt
	certificate            *rdpCertificatePrompt
	sess                   *sessionView
	status                 string // error or notice shown on the library
	settings               *settings
	found                  []discovery.Service
	scanning               bool
	scanCancel             context.CancelFunc
	deleting               *connection.Profile
	vault                  credentials.Vault
	keyboardCapture        func(bool)
	switchInputSource      func(func(error))
	appearance             func(bool)
	systemBars             func(color.NRGBA)
	softwareKeyboard       func(bool)
	softwareKeyboardActive bool
	nativeComposition      terminalNativeComposition
	haptic                 func()
	// The window's content size in pixels and pixels per dp, from the last
	// frame. RDP requests a desktop that fills it at native resolution.
	viewPx     image.Point
	pxPerDp    float32
	safeTop    float32
	safeBottom float32
	safeLeft   float32
	safeRight  float32
	// A dropped session redials after a backoff; nil when none is pending.
	pending *reconnect
	// -connect: dialled once on Start, never saved.
	autoConnect  *connection.Profile
	autoPassword string
	// WireGuard tunnels the sessions run through, shared by reconnects.
	tunnels      tunnel.Pool
	tunnelImport *tunnelImport
	// scanQR reads a QR code with the camera; nil where there is none.
	scanQR          func(done func(text string, err error))
	keepAlive       func(bool) error
	backgroundState func() (background, expired bool)
	configurePiP    func(width, height int)
	enterPiP        func(width, height int) bool
	inPiPCheck      func() bool
	pipConfigured   bool
	pipSize         image.Point
	keepAliveActive bool
	inBackground    bool
	parked          *sessionView
}

type Options struct {
	ExternalTitlebar     bool
	Host, User, Password string
	// Proto overrides the prefilled protocol (vnc, mac, rdp) and RDPCert
	// trusts that certificate. Connect dials on startup without saving.
	Proto, RDPCert   string
	Connect          bool
	KeyboardCapture  func(bool)
	HardwareKeyboard func() bool
	UnobscuredCanvas func() image.Point // full native safe area, in pixels, independent of IME visibility
	Appearance       func(dark bool)
	SystemBars       func(background color.NRGBA)
	// SoftwareKeyboard scopes native composition retention to a remote session.
	SoftwareKeyboard  func(keepOpen bool)
	SwitchInputSource func(done func(error))
	// Haptic taps the Taptic Engine when a touch selection starts; nil
	// where there is none.
	Haptic func()
	// ScanQR shows the camera and reports the first QR code's text, or an
	// error (ErrScanCancelled when the user closed it); nil where there is
	// no camera support.
	ScanQR func(done func(text string, err error))
	// KeepAlive protects only an active mobile connection. BackgroundState
	// reports the native five-minute lease, including early OS expiration.
	KeepAlive       func(bool) error
	BackgroundState func() (background, expired bool)
	ConfigurePiP    func(width, height int)
	EnterPiP        func(width, height int) bool
	InPiP           func() bool
}

func New(options Options, storage *store.Store, vault credentials.Vault) *App {
	a := &App{store: storage, vault: vault, keyboardCapture: options.KeyboardCapture, switchInputSource: options.SwitchInputSource, appearance: options.Appearance, systemBars: options.SystemBars, softwareKeyboard: options.SoftwareKeyboard, haptic: options.Haptic, scanQR: options.ScanQR}
	a.externalTitlebar = options.ExternalTitlebar
	a.hardwareKeyboard = options.HardwareKeyboard
	a.unobscuredCanvas = options.UnobscuredCanvas
	a.desktop = runtime.GOOS != "ios" && runtime.GOOS != "android"
	a.keepAlive, a.backgroundState = options.KeepAlive, options.BackgroundState
	a.configurePiP, a.enterPiP, a.inPiPCheck = options.ConfigurePiP, options.EnterPiP, options.InPiP
	a.lib = &library{a: a}
	if options.Host != "" || options.User != "" {
		protocol := connection.ProtocolVNC
		if options.User != "" {
			protocol = connection.ProtocolMac
		}
		if options.Proto != "" {
			protocol = options.Proto
		}
		c := connection.Profile{Host: options.Host, User: options.User, Proto: protocol, Quality: connection.QualityAuto, Clip: true, RDPCert: options.RDPCert}
		if options.Connect {
			c.AdaptiveDisplay = c.SupportsAdaptiveDisplay()
			a.autoConnect, a.autoPassword = &c, options.Password
		} else {
			a.openEditor(c)
			a.editor.password = options.Password
		}
	}
	return a
}

func (a *App) Start() {
	// Do not request local network access over the first-run choices.
	if a.editor == nil && a.autoConnect == nil && !a.store.PreferencesSnapshot().WelcomeSeen && len(a.store.List()) == 0 {
		a.welcome = true
		return
	}
	a.scan()
	// Explicit developer launch only; reuse the existing vault without exporting credentials.
	if target := os.Getenv("MIRAGE_DIAGNOSTIC_CONNECT_HOST"); target != "" && os.Getenv("MIRAGE_VIDEO_TRACE") == "1" {
		for _, profile := range a.store.List() {
			host, _, err := net.SplitHostPort(profile.Host)
			if err != nil {
				host = profile.Host
			}
			if host == target && profile.Proto == connection.ProtocolVNC {
				core.Update(func() { a.connect(profile) })
				return
			}
		}
	}

	// Direct adaptive Mac launches need the first measured desktop viewport.
	if a.desktop && a.autoConnect != nil && a.autoConnect.Proto == connection.ProtocolMac && a.autoConnect.AdaptiveDisplay {
		return
	}
	a.startAutoConnect()
}

func (a *App) startAutoConnect() {
	if c := a.autoConnect; c != nil {
		a.autoConnect = nil
		core.Update(func() { a.dial(*c, a.autoPassword) })
	}
}

func (a *App) Close() {
	a.parked = nil
	defer a.setKeepAlive(false)
	if a.softwareKeyboard != nil {
		a.softwareKeyboard(false)
	}
	if a.scanCancel != nil {
		a.scanCancel()
	}
	a.cancelReconnect()
	for _, s := range a.allSessions() {
		a.sess = s
		a.disconnect()
	}
	a.tunnels.Close()
	if a.keyboardCapture != nil {
		a.keyboardCapture(false)
	}
}

const maxReconnects = 10

type reconnect struct {
	timer    *time.Timer
	previous *sessionView
}

// reconnectDelay is 0 for the first attempt, then 1, 2, 4… seconds up to 30.
func reconnectDelay(attempt int) time.Duration {
	if attempt <= 1 {
		return 0
	}
	return min(30*time.Second, time.Second<<min(attempt-2, 5))
}

// reconnectLater redials a session that dropped for a network reason, such
// as iOS suspending the app. Windows reattaches the same desktop. Opening
// another connection, disconnecting or closing the app cancels it.
func (a *App) reconnectLater(previous *sessionView, attempt int, cause error) {
	c := previous.conn
	if attempt > maxReconnects {
		a.status = "Disconnected from " + c.Title() + ": " + cause.Error()
		return
	}
	a.cancelReconnect()
	r := &reconnect{previous: previous}
	a.pending = r
	a.status = fmt.Sprintf("Reconnecting to %s…", c.Title())
	r.timer = time.AfterFunc(reconnectDelay(attempt), func() {
		core.Update(func() {
			if a.pending != r || a.sess != nil {
				return
			}
			a.pending = nil
			a.redial(previous, c)
			if a.sess != nil {
				a.sess.reconnect = attempt
			}
		})
	})
}

// A replacement connection keeps navigation preferences, but starts with the
// keyboard dock closed, just like a new connection.
func (a *App) redial(previous *sessionView, profile connection.Profile) {
	a.dial(profile, previous.password)
	if s := a.sess; s != nil && s != previous {
		s.restoreControls(previous)
	}
}

func (s *sessionView) restoreControls(previous *sessionView) {
	s.collapseKeyboardDock()
	s.screen.keyBarPinned = previous.screen.keyBarPinned
	s.hideBar, s.showInfo = previous.hideBar, previous.showInfo
	s.barEdge, s.barPosition, s.barPlaced = previous.barEdge, previous.barPosition, previous.barPlaced
	s.introDismissed = previous.introDismissed
}

func (a *App) cancelReconnect() {
	if a.pending != nil {
		a.pending.timer.Stop()
		a.pending = nil
	}
}

// resumeSession replaces a connection that may have gone half-open while iOS
// suspended the process. Reusing sessionView.next preserves the normal orderly
// shutdown path and redials with the same credentials once Run returns.
func (a *App) resumeSession() {
	a.resumeSessionWith(func(client *session.Client) { _ = client.Close() })
}

func (a *App) resumeSessionWith(closeClient func(*session.Client)) {
	s := a.sess
	if s == nil || s.connecting || s.client == nil || s.next != nil {
		return
	}
	profile := s.conn
	s.next = &profile
	s.notice = "Restoring connection after returning to the app…"
	go closeClient(s.client)
}

func (a *App) isDarkTheme() bool {
	if a == nil {
		return false
	}
	if a.settings != nil {
		return a.settings.prefs.Appearance == "dark"
	}
	if a.store == nil {
		return false
	}
	return a.store.PreferencesSnapshot().Appearance == "dark"
}

func (a *App) pipAllowed() bool {
	if a == nil || a.enterPiP == nil {
		return false
	}
	if a.store != nil && a.store.PreferencesSnapshot().DisablePiP {
		return false
	}
	return true
}

func (a *App) inPiP() bool {
	return a != nil && a.inPiPCheck != nil && a.inPiPCheck()
}

func (a *App) syncPiP() {
	if a == nil || a.configurePiP == nil {
		return
	}
	allowed := a.pipAllowed()
	// Picture-in-Picture only applies to active graphical desktop sessions
	// (VNC / Mac / RDP), never Home or SSH terminal sessions.
	active := allowed && a.sess != nil && !a.sess.connecting && a.sess.terminalView == nil && a.sess.conn.Proto != connection.ProtocolSSH
	var size image.Point
	if active {
		size = a.sess.size
		if size.X <= 0 || size.Y <= 0 {
			size = image.Pt(16, 9)
		}
	}
	if active != a.pipConfigured || size != a.pipSize {
		a.pipConfigured, a.pipSize = active, size
		mobilebackground.SetAutoPictureInPicture(active)
		a.configurePiP(size.X, size.Y)
	}
}

func (a *App) Render(cx *el.Context) el.Element {
	applyTheme(a.isDarkTheme())
	a.syncPiP()
	if a.welcome {
		return a.welcomePage(cx)
	}
	noModal := a.editor == nil && a.prompt == nil && a.deleting == nil && a.certificate == nil && a.tunnelImport == nil
	if a.desktop && noModal {
		if a.sess == nil && a.settings == nil {
			cx.Shortcut("mod+k", func() {
				cx.Focus("search")
			})
			cx.Shortcut("mod+n", func() {
				a.openEditor(connection.Profile{})
			})
		}
		if a.sess != nil && a.sess.conn.Proto == connection.ProtocolSSH && a.settings == nil {
			cx.Shortcut("mod+t", func() {
				a.sshNewTabHost = nil
				a.sshNewTab = true
			})
		}
	}
	if a.keyboardCapture != nil && (a.sess == nil || a.sess.connecting) {
		a.keyboardCapture(false)
	}
	var root el.Element
	if a.sess != nil {
		root = a.sess.Render(cx)
		if a.inPiP() {
			return root
		}
		if a.desktop && isSSHSession(a.sess) {
			width, _ := cx.ViewportSize()
			body := el.Div().Grow().Pl(a.lib.sessionSidebarExtent(cx, width))
			if !a.unifiedNavigation() {
				body.Child(a.sess.sessionHeader(cx, a.sessionTabBar(cx, width)))
			}
			root = body.Child(root)
		}

		if a.desktop || a.sess.terminal != nil {
			width, _ := cx.ViewportSize()
			if extent := a.lib.sessionSidebarExtent(cx, width); extent > 0 {
				panelWidth := min(sessionSidebarWidth, width)
				root = el.Div().Grow().Child(root, sidebarViewport(extent).Absolute().Left(0).Top(0).Bottom(0).
					Child(a.lib.sessionSidebar(cx).Translate(extent-panelWidth, 0)))
			}
		}
	} else {
		root = a.lib.Render(cx)
	}
	if a.sess != nil {
		root = el.Div().Grow().Child(root, a.sess.sessionCorners(cx))
		if pager := a.sess.sessionPagerPill(cx); pager != nil {
			root = el.Div().Grow().Child(root, pager)
		}
	}

	if a.unifiedNavigation() && !a.useLibraryShell() {
		width, height := cx.ViewportSize()
		if sidebar, line := sidebarChrome(cx, a, width, height); sidebar > 0 {
			// Keep the content divider inside this root so its modal overlays
			// cover and dim it along with the rest of the page.
			root = el.Div().Grow().Child(root,
				el.Div().Name("Sidebar divider").Absolute().Left(sidebar-1).Top(0).Bottom(0).W(el.Dp(1)).Bg(line))
		}
	}
	if a.sessionPicker {
		cx.Overlay("session-picker", el.Modal(a.sessionPickerDialog(cx)).KeepOnOutsidePress().OnDismiss(func() { a.sessionPicker = false }))
	}
	if a.sshNewTab {
		cx.Overlay("ssh-new-tab", el.Modal(a.sshNewTabDialog(cx)).KeepOnOutsidePress().OnDismiss(func() {
			a.sshNewTab = false
			a.sshNewTabHost = nil
			a.sshSessionBrowser.pendingEnd = ""
		}))
	}
	if a.sshNewTab && a.sshNewTabHost != nil && a.sshSessionBrowser.pendingEnd != "" {
		cx.Overlay("ssh-end-session", el.Modal(a.endRemoteSSHSessionDialog(cx)).OnDismiss(func() {
			if !a.sshSessionBrowser.ending {
				a.sshSessionBrowser.pendingEnd = ""
			}
		}))
	}
	if a.editor != nil {
		cx.Overlay("editor", el.Modal(a.editor.Render(cx)).KeepOnOutsidePress().OnDismiss(a.closeEditor))
	}
	if a.prompt != nil {
		cx.Overlay("prompt", el.Modal(a.prompt.Render(cx)).OnDismiss(func() { a.prompt = nil }))
	}
	if a.settings != nil {
		cx.Overlay("settings", el.Modal(a.settings.Render(cx)).OnDismiss(a.closeSettings))
	}
	if a.tunnelImport != nil {
		cx.Overlay("tunnel-import", el.Modal(a.tunnelImport.Render(cx)).OnDismiss(func() { a.tunnelImport = nil }))
	}
	if a.deleting != nil {
		cx.Overlay("delete", el.Modal(a.deleteDialog(cx)).OnDismiss(func() { a.deleting = nil }))
	}
	if a.certificate != nil {
		p := a.certificate
		cx.Overlay("rdp-certificate", el.Modal(p.Render(cx)).OnDismiss(func() { p.resolve(false) }))
	}
	return root
}

func (a *App) openEditor(c connection.Profile) { a.editor = newEditor(a, c) }
func (a *App) closeEditor()                    { a.editor = nil }

// connect asks for the password of a saved connection, then dials.
func (a *App) connect(c connection.Profile) {
	if c.Remember && a.vault != nil {
		go func() {
			password, err := a.vault.Get(c.ID)
			core.Update(func() {
				if err == nil {
					a.dial(c, password)
				} else {
					a.status = err.Error()
					a.prompt = &prompt{a: a, c: c}
				}
			})
		}()
		return
	}
	a.prompt = &prompt{a: a, c: c}
}

// dial opens a session for c.
func (a *App) dial(c connection.Profile, password string) {

	c = sshConnectionForNewTab(c)
	a.cancelReconnect() // a new connection supersedes a pending redial
	a.parked = nil
	a.status = ""
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	scr := newScreen()
	// Desktop Fit uses all available space, including for a smaller Mac
	// framebuffer. Actual Size still selects a one-to-one pixel scale.
	scr.upscale = a.desktop
	scr.syncDesktopMods = a.desktop && runtime.GOOS == "linux"
	scr.keyboardCapture = a.keyboardCapture
	scr.clipboard = c.Clip
	scr.haptic = a.haptic
	s := &sessionView{a: a, conn: c, password: password, screen: scr, cancel: cancel, connecting: true, started: time.Now(), rateAt: time.Now(), hideBar: !a.desktop, keyboardCollapsed: true, barEdge: toolbarRight, showInfo: os.Getenv("MIRAGE_DIAGNOSTICS") == "1"}
	if a.desktop {
		s.hideBar, s.sidebarCollapsed = true, true
	}
	s.screen.keyBarPinned = a.store.Preferences().KeyBarPinned
	a.trackSession(s)
	if c.Proto == connection.ProtocolSSH {
		a.addSSHTab(s)
	} else {
		a.selectSession(s)
	}
	s.ended = make(chan struct{})
	a.updateKeepAlive()
	if c.Proto == connection.ProtocolSSH {
		a.dialSSH(s, ctx)
		return
	}
	if !a.desktop && (c.Proto == connection.ProtocolVNC || c.Proto == connection.ProtocolMac) {
		scr.onThreeFingerEdit = func(letter uint32) { scr.shortcut(s.editModifier(), letter) }
	}
	if c.Proto == connection.ProtocolVNC {
		if c.VNCDisplayID != nil {
			s.displayID, s.displaySelected = *c.VNCDisplayID, true
		}
		scr.rejectBlackCursorBlock = true
		scr.respectCursorHidden = true
		scr.wheelDistanceFactor = 6 // 24dp per discrete wheel click in ordinary VNC
	}
	if c.Proto == connection.ProtocolRDP {
		scr.upscale = true       // the desktop is sized to this view
		scr.localMomentum = true // Windows wheel events carry no inertia
		scr.onCanvas = s.remoteCanvas
	}
	if c.Proto == connection.ProtocolMac && c.AdaptiveDisplay {
		scr.upscale = true
	}
	displaySize := a.viewPx
	if !a.desktop && !a.inPiP() && c.Proto == connection.ProtocolMac && c.AdaptiveDisplay {
		displaySize = a.safeCanvasSize()
	}
	callbacks := session.Callbacks{
		OnAudioError:     func(err error) { s.report("Audio playback failed: " + err.Error()) },
		OnClipboardError: func(err error) { s.report("Couldn't paste clipboard: " + err.Error()) },
		OnCertificate: func(ctx context.Context, fingerprint string) bool {
			return a.confirmServerIdentity(s, ctx, fingerprint)
		},
		DisplaySize:     displaySize,
		DisplayScale:    a.pxPerDp,
		FramebufferLock: &scr.fbLock,
		OnPixels:        scr.pixels,
		OnUpdate:        func(fb *frame.Framebuffer, dirty []image.Rectangle) { scr.commit(fb, dirty) },
		OnSnapshot:      scr.captureFinal,
		OnVideoFrame:    scr.videoFrame,
		OnMediaDiagnostics: func(d rfb.MediaDiagnostics) {
			if scr.renderSuspended.Load() {
				return
			}
			core.Update(func() {
				if a.sess == s {
					if d.Fallback != "" && s.media.Fallback == "" {
						s.notice = mediaFallbackNotice(d.Fallback)
					}
					s.media = d
				}
			})
		},
		OnResize: func(w, h int) { core.Update(func() { s.size = image.Pt(w, h) }) },
		OnDesktop: func(l rfb.DesktopLayout) {
			core.Update(func() {
				if a.sess != s {
					return
				}
				s.desktop = &l
				s.applyDesktopSelection()
				if c.AdaptiveDisplay && l.DynamicResolution && scr.onCanvas == nil {
					scr.upscale = true
					scr.onCanvas = s.remoteCanvas
					if scr.canvas != (image.Point{}) {
						s.remoteCanvas(scr.canvas)
					}
				}
			})
		},
		OnDisplays: func(l rfb.DisplayLayout) {
			core.Update(func() {
				s.layout = &l
				// The server may scale by itself, off the local network.
				if len(l.Displays) > 0 {
					s.serverScale = l.Displays[0].Scale < 1
				}
			})
		},
		OnCursor: func(img *image.RGBA, hot image.Point) {
			scr.receiveCursor(img, hot)
		},
		OnCutText: func(text string) {
			if c.Clip {
				core.Update(func() { scr.remoteClipboard(text) })
			}
		},
		OnClipboard: func(content clip.Content) {
			receivedAt := time.Now()
			core.Update(func() {
				if a.sess == s && c.Clip {
					if scr.cacheRemoteClipboard(content) {
						return
					}
					if input, ok := scr.input.(interface{ RemoteClipboardAt(clip.Content, time.Time) }); ok {
						input.RemoteClipboardAt(content, receivedAt)
					}
				}
			})
		},
	}
	go func() {
		defer close(s.ended)
		defer cancel()
		cfg, tunneled, err := a.tunnelFor(c)
		if err == nil && tunneled {
			var release func()
			callbacks.Tunnel, release, err = a.acquireTunnel(ctx, cfg)
			if err == nil {
				defer release()
			}
		}
		if err != nil {
			core.Update(func() { a.fail(s, err) })
			return
		}
		cl, err := session.Dial(ctx, c, password, callbacks)
		if err != nil {
			if tunneled {
				a.tunnels.Invalidate(cfg.ID)
			}
			core.Update(func() { a.fail(s, err) })
			return
		}
		core.Update(func() {
			if !a.hasSession(s) { // closed meanwhile
				cl.Close()
				return
			}
			scr.attach(cl)
			if cl.AppleVirtualDisplay {
				// The handshake already configured this canvas. Only a real
				// resize during or after the dial should arm the resize timer.
				scr.onCanvas = s.remoteCanvas
				if scr.canvas == (image.Point{}) {
					scr.canvas = displaySize
				}
			}
			a.store.Touch(c.ID)
			s.client, s.name, s.connecting = cl, cl.Name, false
			a.updateSessionRendering()
			if scr.onCanvas != nil && scr.canvas.X > 0 && scr.canvas.Y > 0 && (!cl.AppleVirtualDisplay || scr.canvas != displaySize) {
				s.remoteCanvas(scr.canvas)
			}
			s.serverScale = cl.ServerScale > 0 && cl.ServerScale < 1
			s.started, s.rateAt = time.Now(), time.Now()
			s.rateFrames, s.rateBytes = scr.stats(), cl.ReceivedBytes()
		})
		err = cl.Run()
		thumb := scr.snapshot()
		scr.close()
		if thumb != nil {
			a.store.SaveThumbnail(c.ID, thumb)
		}
		core.Update(func() {
			a.forgetSession(s)
			if a.sess != s {
				a.updateKeepAlive()
				return
			}
			defer a.updateKeepAlive()
			a.sess = nil
			if s.next != nil {
				a.redial(s, *s.next)
				return
			}
			if a.backgroundState != nil {
				if background, _ := a.backgroundState(); background {
					a.parked = s
					return
				}
			}
			if session.Retryable(err) {
				a.reconnectLater(s, 1, err)
				return
			}
			if err != nil {
				a.status = "Disconnected from " + c.Title() + ": " + err.Error()
			}
		})
	}()
}

func (a *App) fail(s *sessionView, err error) {
	if s.conn.Proto == connection.ProtocolSSH {
		a.finishSSHTab(s, "Couldn't connect: "+err.Error())
		return
	}
	a.forgetSession(s)
	if a.sess != s {
		return
	}
	defer a.updateKeepAlive()
	a.sess = nil
	if s.reconnect > 0 && session.Retryable(err) {
		a.reconnectLater(s, s.reconnect+1, err)
		return
	}
	var ae *session.AuthError
	switch {
	case errors.As(err, &ae):
		a.status = "Couldn't sign in: " + ae.Error()
		a.prompt = &prompt{a: a, c: s.conn, err: "Couldn't sign in. Check your username and password and try again."}
	case errors.Is(err, context.Canceled):
	case errors.Is(err, context.DeadlineExceeded):
		a.status = "Connection timed out: " + s.conn.Host
		// RDP wraps deadline errors with the handshake stage and elapsed
		// time. Keep that evidence visible instead of discarding it here.
		if err != context.DeadlineExceeded {
			a.status += "\n" + err.Error()
		}
	default:
		a.status = "Couldn't connect: " + err.Error()
	}
}

// disconnect cancels a connection in progress or closes the session.
func (a *App) disconnect() {
	a.parked = nil
	a.closeSession(a.sess)
}

func (a *App) closeSession(s *sessionView) {
	if s == nil {
		return
	}
	if s == a.sess {
		a.parked = nil
		if a.lib != nil {
			a.lib.sessionTarget = nil
		}
	}
	defer a.updateKeepAlive()
	if s.conn.Proto == connection.ProtocolSSH {
		a.closeSSHTab(s)
		return
	}
	a.forgetSession(s)
	if s.sshIdentity != nil {
		s.sshIdentity.resolve(false)
	}
	defer a.selectRemainingSession()
	s.next = nil
	if s == a.sess {
		if s.screen.keyboardCapture != nil {
			s.screen.keyboardCapture(false)
		}
		a.sess = nil
	}
	if a.certificate != nil && a.certificate.s == s {
		a.certificate.resolve(false)
	}
	if s.connecting {
		s.cancel()
		return
	}
	if s.terminal != nil {
		go s.terminal.Close()
	}
	if s.client != nil {
		go s.client.Close()
	}
}
