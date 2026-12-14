package rdp

import (
	"context"
	"image"
	"io"
	"net"
	"sync"

	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/media/video"
)

// Config controls an RDP connection. Certificate confirmation runs before
// credentials are sent. Picture callbacks follow the shared framebuffer
// and native video-buffer ownership rules used by session.Callbacks.
type Config struct {
	Username, Domain, Password string
	DesktopSize                image.Point
	DesktopScale               uint32
	KeyboardLayout             uint32
	AVC                        bool
	CertFingerprint            string
	// OnCertificate must return when ctx is canceled (including an open UI
	// prompt). Returning true explicitly trusts the SHA-256 leaf fingerprint.
	OnCertificate func(ctx context.Context, fingerprint string) bool

	FramebufferLock sync.Locker
	OnPixels        func(*frame.Framebuffer, image.Rectangle)
	OnUpdate        func(*frame.Framebuffer, []image.Rectangle)
	// OnSnapshot receives the last composed framebuffer during graphics
	// shutdown, while FramebufferLock is held and before its storage is
	// released. The framebuffer is borrowed and must be copied by the caller.
	OnSnapshot   func(*frame.Framebuffer)
	OnVideoFrame func(video.Frame)
	OnResize     func(int, int)
	OnCursor     func(*image.RGBA, image.Point)
	OnCutText    func(string)
	// Clipboard joins the cliprdr channel; OnCutText receives remote text
	// and Client.CutText publishes local text.
	Clipboard bool
	// Audio joins rdpsnd, rdpdr and the audio DVC. OnAudio receives signed
	// 16-bit interleaved PCM, borrowed for the duration of the call.
	Audio            bool
	OnAudio          func(sampleRate, channels int, pcm []byte)
	MaxPendingFrames int
	// Dial, when set, opens the TCP connection instead of the system's
	// network, e.g. through a WireGuard tunnel.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)

	// Reserved for a future RDP-aware trace/replay format. Dial rejects
	// non-nil writers rather than silently ignoring content recording.
	Trace, Record         io.Writer
	ConnectionDiagnostics bool
}
