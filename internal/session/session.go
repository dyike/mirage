package session

import (
	"context"
	"errors"
	"image"
	"os"
	"runtime"
	"sync"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/inputtrace"
	"github.com/dyike/mirage/pkg/clip"
	"github.com/dyike/mirage/pkg/media/audio"
	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/media/video"
	"github.com/dyike/mirage/pkg/protocol/rdp"
	"github.com/dyike/mirage/pkg/protocol/rfb"
	"github.com/dyike/mirage/pkg/protocol/tunnel"
)

func init() {
	rfb.SetTracer(rfb.Tracer{
		Printf: inputtrace.Printf,
		Video:  inputtrace.Video,
		Cursor: inputtrace.Cursor,
	})
}

type Callbacks struct {
	FramebufferLock    sync.Locker
	OnPixels           func(*frame.Framebuffer, image.Rectangle)
	OnUpdate           func(*frame.Framebuffer, []image.Rectangle)
	OnSnapshot         func(*frame.Framebuffer)
	OnVideoFrame       func(video.Frame)
	OnResize           func(int, int)
	OnDisplays         func(rfb.DisplayLayout)
	OnDesktop          func(rfb.DesktopLayout)
	OnCursor           func(*image.RGBA, image.Point)
	OnCutText          func(string)
	OnClipboard        func(clip.Content)
	OnClipboardError   func(error)
	OnMediaDiagnostics func(rfb.MediaDiagnostics)
	OnAudioError       func(error)
	OnCertificate      func(context.Context, string) bool
	// DisplaySize is the local viewport in pixels and DisplayScale its
	// pixels per point. RDP and adaptive Mac sessions size the desktop to
	// match; zero keeps the protocol default.
	DisplaySize  image.Point
	DisplayScale float32
	// Tunnel, when set, carries the session instead of the system's
	// network. The caller keeps it running until the session ends.
	Tunnel *tunnel.Tunnel
}

type Client struct {
	mic                 microphone
	Name                string
	AppleVirtualDisplay bool
	ServerScale         float64
	Input               *Input
	client              remote
	audio               *pcmOutput // Remote PCM sound, closed when the session ends
	rdpScale            uint32     // explicit Windows scale; 0 follows the automatic policy
}

// remote is the session lifecycle and control API shared by protocols.
// Protocol-specific metadata stays at the dial boundary.
type remote interface {
	Run() error
	Close() error
	Refresh() error
	ReceivedBytes() int64
	SetServerScale(float64) error
	SelectDisplay(uint32) error
}

var (
	_ remote      = (*rfb.Client)(nil)
	_ inputTarget = (*rfb.Client)(nil)
	_ remote      = (*rdp.Client)(nil)
	_ inputTarget = (*rdp.Client)(nil)
)

var ErrUnsupportedProtocol = errors.New("session: unsupported remote desktop protocol")

func Dial(ctx context.Context, profile connection.Profile, password string, callbacks Callbacks) (*Client, error) {
	switch profile.Proto {
	case connection.ProtocolMac, connection.ProtocolVNC:
		return dialRFB(ctx, profile, password, callbacks)
	case connection.ProtocolRDP:
		return dialRDP(ctx, profile, password, callbacks)
	default:
		return nil, ErrUnsupportedProtocol
	}
}

func dialRFB(ctx context.Context, profile connection.Profile, password string, callbacks Callbacks) (*Client, error) {
	config := sessionConfig(profile, password, callbacks)
	var out *pcmOutput
	if profile.Proto == connection.ProtocolVNC {
		out = &pcmOutput{enabled: !profile.NoAudio, onError: callbacks.OnAudioError,
			newPlayer: func(rate, channels int) (pcmPlayback, error) { return audio.NewNetworkPCM(rate, channels) },
		}
		if out.enabled {
			trace := vncAudioTrace{enabled: os.Getenv("MIRAGE_VIDEO_TRACE") == "1"}
			config.OnAudio = func(rate, channels int, pcm []byte) {
				out.push(rate, channels, pcm)
				trace.push(out, pcm)
			}
		}
	}
	client, err := rfb.Dial(ctx, profile.Host, config)
	if err != nil {
		return nil, authenticationError(err)
	}
	session := &Client{Name: client.Name, AppleVirtualDisplay: client.UsesAppleVirtualDisplay(), ServerScale: config.AppleScale, Input: newInput(client, callbacks.OnClipboardError), client: client, audio: out}
	if desktopMicrophone && profile.Proto == connection.ProtocolMac && callbacks.Tunnel == nil {
		session.mic.host = macMicrophoneHost(profile.Host, profile.User)
		session.mic.user = profile.User
	}
	return session, nil
}

func sessionConfig(profile connection.Profile, password string, callbacks Callbacks) rfb.Config {
	size, scale := rdpDesktop(callbacks.DisplaySize, callbacks.DisplayScale, 0)
	encodings := encodingsOverride()
	if encodings == nil && profile.Quality != connection.QualityClear {
		if profile.Proto == connection.ProtocolMac {
			encodings = append([]int32{rfb.EncAppleRGB555}, rfb.DefaultEncodings...)
		} else if profile.Proto == connection.ProtocolVNC {
			// Tight handles text/solid areas losslessly and permits JPEG for complex
			// regions. Clear retains the existing lossless ZRLE preference.
			encodings = append([]int32{rfb.EncH264, rfb.EncTight, rfb.EncPseudoJPEGQuality7}, rfb.DefaultEncodings...)
			// Servers without this extension retain H.264/Tight fallback.
			// Mobile app launches cannot depend on shell environment opt-in.
			if os.Getenv("MIRAGE_VNC_HEVC") != "0" {
				encodings = append([]int32{rfb.EncMirageHEVC}, encodings...)
			}
		}
	}
	config := rfb.Config{
		Microphone:            rfbMicrophone,
		FramebufferLock:       callbacks.FramebufferLock,
		Trace:                 traceWriter(),
		Record:                recordWriter(),
		Encodings:             encodings,
		InFlight:              envInt("MIRAGE_INFLIGHT"),
		AppleScale:            envFloat("MIRAGE_SCALE"),
		Apple:                 profile.Proto == connection.ProtocolMac && os.Getenv("MIRAGE_APPLE") != "0",
		MediaStream:           profile.Proto == connection.ProtocolMac && profile.Quality == connection.QualityAuto && os.Getenv("MIRAGE_MEDIA") != "0",
		DynamicResolution:     profile.AdaptiveDisplay,
		DesktopSize:           size,
		DesktopScale:          scale,
		Password:              password,
		OnPixels:              callbacks.OnPixels,
		OnUpdate:              callbacks.OnUpdate,
		OnVideoFrame:          callbacks.OnVideoFrame,
		OnResize:              callbacks.OnResize,
		OnDisplays:            callbacks.OnDisplays,
		OnDesktop:             callbacks.OnDesktop,
		Diagnostics:           os.Getenv("MIRAGE_DIAGNOSTICS") == "1",
		ConnectionDiagnostics: os.Getenv("MIRAGE_CONNECTION_DIAGNOSTICS") == "1",
		Network:               os.Getenv("MIRAGE_NETWORK"),
		OnMediaDiagnostics:    callbacks.OnMediaDiagnostics,
		OnCursor:              callbacks.OnCursor,
	}
	config.Username = profile.User
	config.ServerFingerprint = profile.VNCFingerprint
	config.OnServerIdentity = callbacks.OnCertificate
	if callbacks.Tunnel != nil {
		config.Dialer = callbacks.Tunnel
		// The tunnel's interface is not a local network, whatever the
		// server's address looks like.
		if config.Network == "" {
			config.Network = rfb.NetworkRemote
		}
	}
	if config.MediaStream {
		// Choose the video negotiation mode independently of bandwidth:
		// local iPad sessions should not inherit the WAN bitrate cap.
		config.MediaRemoteDesktop = runtime.GOOS == "ios"
		config.MediaMaxBitrate = profile.VideoBitrateLimit()
	}
	if profile.Clip {
		config.OnCutText = callbacks.OnCutText
		if config.Apple && config.MediaStream {
			config.OnClipboard = callbacks.OnClipboard
		}
	}
	return config
}

func (c *Client) Run() error {
	defer c.mic.close()
	defer c.Input.Close()
	if c.audio != nil {
		defer c.audio.close()
	}
	return c.client.Run()
}

func (c *Client) Close() error {
	c.mic.close()
	c.Input.Close()
	return c.client.Close()
}

type pauseRemote interface {
	SetPaused(bool)
}

// SetPaused pauses remote audio playback and framebuffer update requests while
// this session is inactive, and refreshes the screen when resumed.
func (c *Client) SetPaused(paused bool) {
	if c == nil {
		return
	}
	if c.audio != nil {
		c.audio.setPaused(paused)
	}
	if p, ok := c.client.(pauseRemote); ok {
		p.SetPaused(paused)
	}
}

func (c *Client) Refresh() error { return c.client.Refresh() }

func (c *Client) ReceivedBytes() int64 {
	if c.client == nil {
		return 0
	}
	return c.client.ReceivedBytes()
}

func (c *Client) SetServerScale(scale float64) error { return c.client.SetServerScale(scale) }

func (c *Client) SelectDisplay(id uint32) error { return c.client.SelectDisplay(id) }

type presentationRemote interface {
	SubmittedFrames() uint64
	FramesPresented(uint64)
}

// PresentationSeq opts a protocol into logical-frame presentation tracking.
// RFB uses the same draw acknowledgements for negotiated adaptive feedback.
func (c *Client) PresentationSeq() (uint64, bool) {
	if p, ok := c.client.(presentationRemote); ok {
		return p.SubmittedFrames(), true
	}
	return 0, false
}

func (c *Client) FramesPresented(seq uint64) {
	if p, ok := c.client.(presentationRemote); ok {
		p.FramesPresented(seq)
	}
}
