package rdp

import (
	_ "embed"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"

	"github.com/dyike/mirage/pkg/media/video"
)

// A synthetic, independently encoded red H.264 picture. Merely finding an
// MFT/plugin does not establish that its driver can actually decode a frame.
//
//go:embed testdata/avc-probe.h264
var avcProbe []byte

// RDP masks and graphics commands are ordered. An asynchronously decoded
// picture must be composed against its own mask before the next command.
// Unlike a standalone video stream, dropping/presenting only the newest frame
// would discard valid masked updates or paint old pixels over newer fills.
type orderedAVCDecoder struct {
	inner                      avcDecoder
	onFrame                    func(video.Frame)
	mu                         sync.Mutex
	waiting, delivered, failed bool
	ready                      chan struct{}
	wait                       time.Duration
}

func newNativeAVCDecoder(onFrame func(video.Frame)) (avcDecoder, error) {
	if (runtime.GOOS == "darwin" || runtime.GOOS == "ios") && runtime.GOARCH == "arm64" {
		return video.NewDecoder(video.H264, onFrame)
	}
	d := &orderedAVCDecoder{onFrame: onFrame, ready: make(chan struct{}, 1), wait: 2 * time.Second}
	inner, err := video.NewDecoder(video.H264, d.frame)
	if err != nil {
		return nil, err
	}
	d.inner = inner
	return d, nil
}

func (d *orderedAVCDecoder) NativeSurfaces() bool        { return false }
func (d *orderedAVCDecoder) SetCPUFrames(bool)           { d.inner.SetCPUFrames(true) }
func (d *orderedAVCDecoder) Status() video.DecoderStatus { return d.inner.Status() }

func (d *orderedAVCDecoder) frame(f video.Frame) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.waiting || d.delivered || d.failed {
		return
	}
	// Borrowed pixels are copied by onFrame while their native map is valid.
	d.onFrame(f)
	d.delivered = true
	d.ready <- struct{}{}
}

func (d *orderedAVCDecoder) Decode(nals [][]byte) error {
	d.mu.Lock()
	if d.failed {
		d.mu.Unlock()
		return errors.New("rdp: ordered AVC decoder is closed or failed")
	}
	d.waiting, d.delivered = true, false
	select {
	case <-d.ready:
	default:
	}
	d.mu.Unlock()
	defer func() { d.mu.Lock(); d.waiting = false; d.mu.Unlock() }()
	if err := d.inner.Decode(nals); err != nil {
		return err
	}
	timer := time.NewTimer(d.wait)
	defer timer.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-d.ready:
			return nil
		case <-tick.C:
			if message := d.inner.Status().Error; message != "" {
				d.mu.Lock()
				d.failed = true
				d.mu.Unlock()
				return errors.New(message)
			}
		case <-timer.C:
			d.mu.Lock()
			d.failed = true
			d.mu.Unlock()
			// A late callback must never match the next packet's output.
			return errors.New("rdp: timed out waiting for an AVC picture")
		}
	}
}

func (d *orderedAVCDecoder) Close() {
	d.mu.Lock()
	d.failed = true
	d.waiting = false
	d.mu.Unlock()
	d.inner.Close()
}

func prepareAVC(enabled bool) bool {
	if !enabled {
		return false
	}
	return probeAVC() == nil
}

func probeAVC() error {
	d, err := newNativeAVCDecoder(func(video.Frame) {})
	if err != nil {
		return err
	}
	defer d.Close()
	d.SetCPUFrames(false)
	if err := d.Decode(video.SplitAnnexB(avcProbe)); err != nil {
		return fmt.Errorf("rdp: AVC capability probe: %w", err)
	}
	if status := d.Status(); status.HardwareKnown && !status.Hardware {
		return errors.New("rdp: H.264 hardware decoding is unavailable")
	}
	return nil
}
