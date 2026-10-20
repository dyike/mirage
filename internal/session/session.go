package session

import (
	"context"
	"errors"
	"image"
	"os"
	"runtime"
	"sync"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
	"github.com/dyike/mirage/internal/video"
)

type Callbacks struct {
	FramebufferLock    sync.Locker
	OnPixels           func(*rfb.Framebuffer, image.Rectangle)
	OnUpdate           func(*rfb.Framebuffer, []image.Rectangle)
	OnVideoFrame       func(video.Frame)
	OnResize           func(int, int)
	OnDisplays         func(rfb.DisplayLayout)
	OnCursor           func(*image.RGBA, image.Point)
	OnCutText          func(string)
	OnMediaDiagnostics func(rfb.MediaDiagnostics)
}

type Client struct {
	Name        string
	ServerScale float64
	Input       *Input
	client      *rfb.Client
}

var ErrUnsupportedProtocol = errors.New("session: unsupported remote desktop protocol")

func Dial(ctx context.Context, profile connection.Profile, password string, callbacks Callbacks) (*Client, error) {
	if profile.Proto != connection.ProtocolMac && profile.Proto != connection.ProtocolVNC {
		return nil, ErrUnsupportedProtocol
	}
	config := sessionConfig(profile, password, callbacks)
	client, err := rfb.Dial(ctx, profile.Host, config)
	if err != nil {
		return nil, err
	}
	return &Client{Name: client.Name, ServerScale: config.AppleScale, Input: newInput(client), client: client}, nil
}

func sessionConfig(profile connection.Profile, password string, callbacks Callbacks) rfb.Config {
	encodings := encodingsOverride()
	if encodings == nil && profile.Quality != connection.QualityClear {
		encodings = append([]int32{rfb.EncAppleRGB555}, rfb.DefaultEncodings...)
	}
	config := rfb.Config{
		FramebufferLock:       callbacks.FramebufferLock,
		Trace:                 traceWriter(),
		Record:                recordWriter(),
		Encodings:             encodings,
		InFlight:              envInt("MIRAGE_INFLIGHT"),
		AppleScale:            envFloat("MIRAGE_SCALE"),
		Apple:                 profile.Proto == connection.ProtocolMac && os.Getenv("MIRAGE_APPLE") != "0",
		MediaStream:           profile.Proto == connection.ProtocolMac && profile.Quality == connection.QualityAuto && os.Getenv("MIRAGE_MEDIA") != "0",
		Password:              password,
		OnPixels:              callbacks.OnPixels,
		OnUpdate:              callbacks.OnUpdate,
		OnVideoFrame:          callbacks.OnVideoFrame,
		OnResize:              callbacks.OnResize,
		OnDisplays:            callbacks.OnDisplays,
		Diagnostics:           os.Getenv("MIRAGE_DIAGNOSTICS") == "1",
		ConnectionDiagnostics: os.Getenv("MIRAGE_CONNECTION_DIAGNOSTICS") == "1",
		Network:               os.Getenv("MIRAGE_NETWORK"),
		OnMediaDiagnostics:    callbacks.OnMediaDiagnostics,
		OnCursor:              callbacks.OnCursor,
	}
	if profile.Proto == connection.ProtocolMac {
		config.Username = profile.User
	}
	if config.MediaStream {
		// Choose the video negotiation mode independently of bandwidth:
		// local iPad sessions should not inherit the WAN bitrate cap.
		config.MediaRemoteDesktop = runtime.GOOS == "ios"
		config.MediaMaxBitrate = profile.VideoBitrateLimit()
	}
	if profile.Clip {
		config.OnCutText = callbacks.OnCutText
	}
	return config
}

func (c *Client) Run() error {
	defer c.Input.Close()
	return c.client.Run()
}

func (c *Client) Close() error {
	c.Input.Close()
	return c.client.Close()
}

func (c *Client) Refresh() error { return c.client.Refresh() }

func (c *Client) ReceivedBytes() int64 { return c.client.ReceivedBytes() }

func (c *Client) SetServerScale(scale float64) error { return c.client.SetServerScale(scale) }

func (c *Client) SelectDisplay(id uint32) error { return c.client.SelectDisplay(id) }
