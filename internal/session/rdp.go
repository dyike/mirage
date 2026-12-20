package session

import (
	"context"
	"errors"
	"image"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/media/audio"
	"github.com/dyike/mirage/pkg/protocol/rdp"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// AuthError is the protocol-independent credential rejection used by UI.
// Unwrap preserves protocol details and existing errors.As callers.
type AuthError struct{ Err error }

func (e *AuthError) Error() string { return e.Err.Error() }
func (e *AuthError) Unwrap() error { return e.Err }

func authenticationError(err error) error {
	var rfbAuth *rfb.AuthError
	var rdpAuth *rdp.AuthError
	if errors.As(err, &rfbAuth) || errors.As(err, &rdpAuth) {
		return &AuthError{err}
	}
	return err
}

func rdpConfig(p connection.Profile, password string, cb Callbacks) (rdp.Config, error) {
	user, domain := p.User, ""
	if i := strings.IndexByte(user, '\\'); i >= 0 {
		domain, user = user[:i], user[i+1:]
		if domain == "" || user == "" || strings.ContainsRune(user, '\\') {
			return rdp.Config{}, errors.New("session: RDP username must be user, user@domain, or DOMAIN\\user")
		}
	}
	size, scale := rdpDesktop(cb.DisplaySize, cb.DisplayScale, p.RDPScalePercent())
	var dial func(context.Context, string, string) (net.Conn, error)
	if cb.Tunnel != nil {
		dial = cb.Tunnel.DialContext
	}
	return rdp.Config{Dial: dial, Username: user, Domain: domain, Password: password, DesktopSize: size, DesktopScale: scale, AVC: p.Quality != connection.QualityClear, CertFingerprint: p.RDPCert, OnCertificate: cb.OnCertificate,
		ConnectionDiagnostics: os.Getenv("MIRAGE_CONNECTION_DIAGNOSTICS") == "1",
		FramebufferLock:       cb.FramebufferLock, OnPixels: cb.OnPixels, OnUpdate: cb.OnUpdate, OnSnapshot: cb.OnSnapshot, OnVideoFrame: cb.OnVideoFrame, OnResize: cb.OnResize, OnCursor: cb.OnCursor,
		Clipboard: p.Clip, OnCutText: cb.OnCutText,
		// Like Microsoft's clients, play the remote audio on this device.
		Audio: !p.NoAudio && os.Getenv("MIRAGE_RDP_AUDIO") != "0"}, nil
}

// rdpDesktop requests a desktop at the viewport's native pixel size, with
// Windows scaling independent of the viewer's zoom. Auto caps the local
// density at 200%: phone densities of 263–350% otherwise leave too little
// logical desktop space. An explicit preference also survives rotation.
// Widths are even (MS-RDPEDISP); sizes outside 200..8192 use the default.
func rdpDesktop(view image.Point, pxPerPoint float32, requested uint32) (image.Point, uint32) {
	w, h := view.X&^1, view.Y
	if w < 200 || h < 200 || w > 8192 || h > 8192 {
		return image.Point{}, 0
	}
	if requested >= 100 && requested <= 500 {
		return image.Pt(w, h), requested
	}
	// Clamp before conversion so unknown/negative density cannot wrap to a
	// huge unsigned value. Zero means a standard-density display.
	scale := uint32(min(float32(2), max(float32(1), pxPerPoint))*100 + 0.5)
	return image.Pt(w, h), scale
}

func dialRDP(ctx context.Context, p connection.Profile, password string, cb Callbacks) (*Client, error) {
	cfg, err := rdpConfig(p, password, cb)
	if err != nil {
		return nil, err
	}
	out := &pcmOutput{enabled: cfg.Audio, onError: cb.OnAudioError}
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		out.idleAfter = 3 * time.Second
	}
	if cfg.Audio {
		cfg.OnAudio = out.push
	}
	cl, err := rdp.Dial(ctx, p.Host, cfg)
	if err != nil {
		return nil, authenticationError(err)
	}
	return &Client{Name: cl.Name, Input: newInput(cl), client: cl, audio: out, rdpScale: p.RDPScalePercent()}, nil
}

// Resize asks the remote desktop to fill a view of view pixels at
// pxPerPoint pixels per point. RDP and capable adaptive Mac/VNC servers
// support it; other servers ignore it.
func (c *Client) Resize(view image.Point, pxPerPoint float32) error {
	r, ok := c.client.(interface{ Resize(int, int, uint32) error })
	if !ok {
		return nil
	}
	size, scale := rdpDesktop(view, pxPerPoint, c.rdpScale)
	if size == (image.Point{}) {
		return nil
	}
	return r.Resize(size.X, size.Y, scale)
}

func (c *Client) RDPStats() (rdp.GraphicsStats, rdp.FrameStats, bool) {
	if r, ok := c.client.(*rdp.Client); ok {
		return r.GraphicsStats(), r.FrameStats(), true
	}
	return rdp.GraphicsStats{}, rdp.FrameStats{}, false
}

// RDPAudioStatus distinguishes receiving PCM from successful local playback.
type RDPAudioStatus struct {
	Enabled              bool
	SampleRate, Channels int
	ReceivedBytes        int64
	Playback             audio.PlaybackStatus
}

func (c *Client) RDPAudioStatus() (RDPAudioStatus, bool) {
	if c.audio == nil {
		return RDPAudioStatus{}, false
	}
	return c.audio.status(), true
}

type pcmPlayback interface {
	Push([]byte) error
	Close()
	Status() audio.PlaybackStatus
}

// The output lock serializes format changes and shutdown with incoming PCM.
// Error callbacks run outside it so UI readers cannot deadlock the receiver.
type pcmOutput struct {
	idleAfter               time.Duration
	idleTimer               *time.Timer
	lastPush                time.Time
	mu                      sync.Mutex
	player                  pcmPlayback
	newPlayer               func(int, int) (pcmPlayback, error)
	onError                 func(error)
	rate, chs               int
	received                int64
	enabled, closed, paused bool
	err                     error
}

func (o *pcmOutput) setPaused(paused bool) {
	o.mu.Lock()
	o.paused = paused
	var player pcmPlayback
	if paused && o.player != nil {
		player = o.player
		o.player = nil
	}
	o.mu.Unlock()
	if player != nil {
		player.Close()
	}
}

func (o *pcmOutput) push(rate, channels int, pcm []byte) {
	o.mu.Lock()
	if o.closed || o.paused || len(pcm) == 0 {
		o.mu.Unlock()
		return
	}
	o.received += int64(len(pcm))
	err := o.pushLocked(rate, channels, pcm)
	if err == nil && o.idleAfter > 0 {
		o.lastPush = time.Now()
		if o.idleTimer == nil {
			o.idleTimer = time.AfterFunc(o.idleAfter, o.closeIdle)
		}
	}
	report := err != nil && (o.err == nil || o.err.Error() != err.Error())
	o.err = err
	callback := o.onError
	o.mu.Unlock()
	if report && callback != nil {
		callback(err)
	}
}

func (o *pcmOutput) pushLocked(rate, channels int, pcm []byte) error {
	if o.player == nil || rate != o.rate || channels != o.chs {
		if o.player != nil {
			o.player.Close()
			o.player = nil
		}
		o.rate, o.chs = rate, channels
		create := o.newPlayer
		if create == nil {
			create = func(rate, channels int) (pcmPlayback, error) { return audio.NewPCM(rate, channels) }
		}
		p, err := create(rate, channels)
		if err != nil {
			return err
		}
		o.player = p
	}
	if err := o.player.Push(pcm); err != nil {
		o.player.Close()
		o.player = nil
		return err
	}
	return nil
}

func (o *pcmOutput) status() RDPAudioStatus {
	o.mu.Lock()
	defer o.mu.Unlock()
	s := RDPAudioStatus{Enabled: o.enabled, SampleRate: o.rate, Channels: o.chs, ReceivedBytes: o.received}
	if o.player != nil {
		s.Playback = o.player.Status()
	}
	if o.err != nil {
		s.Playback.Error = o.err.Error()
	}
	return s
}

func (o *pcmOutput) close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
	if o.idleTimer != nil {
		o.idleTimer.Stop()
	}
	if o.player != nil {
		o.player.Close()
		o.player = nil
	}
}

// A server may simply stop sending audio after a notification sound.
// Check once per idle interval instead of resetting a timer for each packet.
func (o *pcmOutput) closeIdle() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return
	}
	if remaining := o.idleAfter - time.Since(o.lastPush); remaining > 0 && o.player != nil {
		o.idleTimer.Reset(remaining)
		return
	}
	o.idleTimer = nil
	if o.player != nil {
		o.player.Close()
		o.player = nil
	}
}
