package session

import (
	"context"
	"errors"
	"image"
	"os"
	"strings"
	"sync"

	"github.com/dyike/mirage/internal/audio"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rdp"
	"github.com/dyike/mirage/internal/rfb"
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
	size, scale := rdpDesktop(cb.DisplaySize, cb.DisplayScale)
	return rdp.Config{Username: user, Domain: domain, Password: password, DesktopSize: size, DesktopScale: scale, AVC: p.Quality != connection.QualityClear, CertFingerprint: p.RDPCert, OnCertificate: cb.OnCertificate,
		ConnectionDiagnostics: os.Getenv("MIRAGE_CONNECTION_DIAGNOSTICS") == "1",
		FramebufferLock:       cb.FramebufferLock, OnPixels: cb.OnPixels, OnUpdate: cb.OnUpdate, OnVideoFrame: cb.OnVideoFrame, OnResize: cb.OnResize, OnCursor: cb.OnCursor,
		Clipboard: p.Clip, OnCutText: cb.OnCutText,
		// Like Microsoft's clients, play the remote audio on this device.
		Audio: !p.NoAudio && os.Getenv("MIRAGE_RDP_AUDIO") != "0"}, nil
}

// rdpDesktop requests a desktop at the viewport's native pixel size, with
// Windows scaling matching the local display so text keeps its usual size.
// Widths are even (MS-RDPEDISP); sizes outside 200..8192 use the default.
func rdpDesktop(view image.Point, pxPerPoint float32) (image.Point, uint32) {
	w, h := view.X&^1, view.Y
	if w < 200 || h < 200 || w > 8192 || h > 8192 {
		return image.Point{}, 0
	}
	scale := uint32(pxPerPoint*100 + 0.5)
	return image.Pt(w, h), min(500, max(100, scale))
}

func dialRDP(ctx context.Context, p connection.Profile, password string, cb Callbacks) (*Client, error) {
	cfg, err := rdpConfig(p, password, cb)
	if err != nil {
		return nil, err
	}
	out := &pcmOutput{}
	if cfg.Audio {
		cfg.OnAudio = out.push
	}
	cl, err := rdp.Dial(ctx, p.Host, cfg)
	if err != nil {
		return nil, authenticationError(err)
	}
	return &Client{Name: cl.Name, Input: newInput(cl), client: cl, audio: out}, nil
}

// Resize asks the remote desktop to fill a view of view pixels at
// pxPerPoint pixels per point. Only RDP supports it; others ignore it.
func (c *Client) Resize(view image.Point, pxPerPoint float32) error {
	r, ok := c.client.(interface{ Resize(int, int, uint32) error })
	if !ok {
		return nil
	}
	size, scale := rdpDesktop(view, pxPerPoint)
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

// pcmOutput plays RDP audio, creating a player for each new PCM format.
// The player is not safe for concurrent Push and Close, hence the lock.
type pcmOutput struct {
	mu        sync.Mutex
	player    *audio.Player
	rate, chs int
	closed    bool
}

func (o *pcmOutput) push(rate, channels int, pcm []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return
	}
	if o.player == nil || rate != o.rate || channels != o.chs {
		if o.player != nil {
			o.player.Close()
			o.player = nil
		}
		p, err := audio.NewPCM(rate, channels)
		if err != nil {
			return // no audio output on this platform: drop the sound
		}
		o.player, o.rate, o.chs = p, rate, channels
	}
	o.player.Push(pcm)
}

func (o *pcmOutput) close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
	if o.player != nil {
		o.player.Close()
		o.player = nil
	}
}
