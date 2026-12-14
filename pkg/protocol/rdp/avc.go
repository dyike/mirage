package rdp

import (
	"encoding/binary"
	"image"
	"math/bits"
	"sync"
	"time"

	"github.com/dyike/mirage/pkg/media/video"
)

var errAVC = &ProtocolError{"invalid AVC420 metadata, bitstream or decoded picture"}

type avcDecoder interface {
	Decode([][]byte) error
	SetCPUFrames(bool)
	Close()
	Status() video.DecoderStatus
}

// The backend separates protocol/composition tests from native handles.
// Production uses video.Decoder exclusively; no alternate software H.264
// implementation or FreeRDP library is linked.
type avcBackend interface {
	decoder(func(video.Frame)) (avcDecoder, error)
	retain(uintptr)
	release(uintptr)
	copy(uintptr, *gfxBitmap) error
}

type nativeAVCBackend struct{}

func (nativeAVCBackend) decoder(callback func(video.Frame)) (avcDecoder, error) {
	return newNativeAVCDecoder(callback)
}
func (nativeAVCBackend) retain(b uintptr)  { video.RetainBuffer(b) }
func (nativeAVCBackend) release(b uintptr) { video.ReleaseBuffer(b) }
func (nativeAVCBackend) copy(b uintptr, dst *gfxBitmap) error {
	return video.CopyBGRA(b, dst.pix, dst.w*4, dst.w, dst.h)
}

// pixelCoverage tests the union of masks within one decoded picture. Masks
// from different pictures cannot establish validity for the latest one.
type pixelCoverage struct {
	words             []uint64
	covered, total, w int
}

func (p *pixelCoverage) init(w, h int) {
	p.w, p.total = w, w*h
	p.words = make([]uint64, (p.total+63)/64)
}
func (p *pixelCoverage) reset() { clear(p.words); p.covered = 0 }
func (p *pixelCoverage) mark(r image.Rectangle) {
	if p.covered == p.total {
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for start, end := y*p.w+r.Min.X, y*p.w+r.Max.X; start < end; {
			word, offset := start>>6, start&63
			n := min(64-offset, end-start)
			mask := (^uint64(0) >> (64 - n)) << offset
			added := mask &^ p.words[word]
			p.words[word] |= mask
			p.covered += bits.OnesCount64(added)
			start += n
		}
	}
}

type avcPacket struct {
	rects, bitstream []byte
	dirty            image.Rectangle
}

func parseAVC(data []byte, surface, bounds image.Rectangle) (p avcPacket, err error) {
	if len(data) < 4 {
		return p, errAVC
	}
	n := uint64(binary.LittleEndian.Uint32(data))
	if n > uint64(len(data)-4)/10 || 4+n*10 >= uint64(len(data)) {
		return p, errAVC
	}
	end := 4 + int(n)*10
	p.rects, p.bitstream = data[4:4+int(n)*8], data[end:]
	for rest := p.rects; len(rest) > 0; rest = rest[8:] {
		r := gfxRect(rest)
		if r.Empty() || !r.In(surface) || !r.In(bounds) {
			return avcPacket{}, errAVC
		}
		p.dirty = p.dirty.Union(r)
	}
	return p, nil
}

type surfaceAVC struct {
	surface *gfxSurface
	backend avcBackend
	decoder avcDecoder
	// After a decoder failure (iOS invalidates VideoToolbox sessions in the
	// background), a new decoder waits for the next IDR picture; refresh
	// asks the server to send one. Too many failures end the session.
	needIDR                bool
	failures               []time.Time
	refresh                func()
	nals                   [][]byte
	coverage               pixelCoverage
	video, cpuFresh        bool
	fullPicture            bool // every surface pixel is valid in the last native picture
	avcWritten, cpuWritten bool
	consecutive            int

	// Pending packet metadata and borrowed frame pixels only meet under
	// this lock, because VideoToolbox invokes the callback on a native thread.
	mu              sync.Mutex
	pending         avcPacket
	nativeOnly, got bool
	callbackErr     error
	last            video.Frame // native buffer retained; Pix is never kept after callback
	cpuOnly         bool
}

func newSurfaceAVC(surface *gfxSurface, backend avcBackend) (*surfaceAVC, error) {
	a := &surfaceAVC{surface: surface, backend: backend, cpuFresh: true, nals: make([][]byte, 0, 128)}
	a.coverage.init(surface.w, surface.h)
	decoder, err := backend.decoder(a.onFrame)
	if err != nil {
		return nil, err
	}
	a.decoder = decoder
	if capability, ok := decoder.(interface{ NativeSurfaces() bool }); ok {
		a.cpuOnly = !capability.NativeSurfaces()
	}
	return a, nil
}

func (a *surfaceAVC) onFrame(f video.Frame) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.surface
	if a.got || f.W < s.w || f.H < s.h || f.W > (s.w+15)&^15 || f.H > (s.h+15)&^15 || !a.cpuOnly && (f.Buffer == 0 || f.Surface == 0) {
		a.callbackErr = errAVC
		return
	}
	if !a.nativeOnly {
		if f.Stride <= 0 || f.W > f.Stride/4 || uint64(f.H-1)*uint64(f.Stride)+uint64(f.W)*4 > uint64(len(f.Pix)) {
			a.callbackErr = errAVC
			return
		}
		for rest := a.pending.rects; len(rest) > 0; rest = rest[8:] {
			r := gfxRect(rest)
			for y := r.Min.Y; y < r.Max.Y; y++ {
				copy(s.pix[(y*s.w+r.Min.X)*4:][:r.Dx()*4], f.Pix[y*f.Stride+r.Min.X*4:][:r.Dx()*4])
			}
		}
		a.cpuFresh = true
	} else {
		a.cpuFresh = false
	}
	a.backend.retain(f.Buffer)
	old := a.last.Buffer
	f.Pix = nil
	a.last, a.got = f, true
	a.backend.release(old)
}

// materialize restores the complete CPU backing only at a native/CPU
// transition or before a cache/source read. It never allocates an image.
func (a *surfaceAVC) materialize() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cpuFresh {
		return nil
	}
	if err := a.backend.copy(a.last.Buffer, &a.surface.gfxBitmap); err != nil {
		return err
	}
	a.cpuFresh = true
	return nil
}

func (a *surfaceAVC) nonAVCWrite() error {
	if err := a.materialize(); err != nil {
		return err
	}
	a.video, a.cpuWritten, a.consecutive = false, true, 0
	a.coverage.reset()
	return nil
}

func (a *surfaceAVC) decode(p avcPacket, nativeOnly bool) error {
	full := a.coversSurface(p)
	nativeOnly = nativeOnly && full && !a.cpuOnly
	if !nativeOnly {
		if err := a.materialize(); err != nil {
			return err
		}
	}
	a.mu.Lock()
	a.pending, a.nativeOnly, a.got, a.callbackErr = p, nativeOnly, false, nil
	a.mu.Unlock()
	var splitErr error
	a.nals, splitErr = video.AppendAnnexBBounded(a.nals[:0], p.bitstream, 4096)
	defer func() { clear(a.nals); a.nals = a.nals[:0]; a.mu.Lock(); a.pending = avcPacket{}; a.mu.Unlock() }()
	if splitErr != nil || len(a.nals) == 0 {
		return errAVC
	}
	for _, nal := range a.nals {
		if len(nal) == 0 || nal[0]&0x80 != 0 || nal[0]&31 == 0 || nal[0]&31 > 23 {
			return errAVC
		}
		if nal[0]&31 == 7 {
			if err := validateAVCSPS(nal, a.surface.w, a.surface.h); err != nil {
				return err
			}
		}
	}
	if a.needIDR {
		if !hasIDR(a.nals) {
			return nil // P pictures need references the new decoder lacks
		}
		a.needIDR = false
	}
	a.decoder.SetCPUFrames(!nativeOnly)
	if err := a.decoder.Decode(a.nals); err != nil {
		return a.recover(err)
	}
	a.mu.Lock()
	err, got := a.callbackErr, a.got
	a.mu.Unlock()
	if err != nil {
		return err
	}
	if !got {
		return a.recover(errAVC) // the decoder dropped the picture
	}
	a.fullPicture = full
	if !full {
		// RDP's mask applies to this picture, even after a long full-screen
		// video. Its unmasked pixels may contain arbitrary encoder scratch.
		a.video, a.consecutive = false, 0
	}
	if !p.dirty.Empty() {
		a.avcWritten = true
	}
	return nil
}

func (a *surfaceAVC) coversSurface(p avcPacket) bool {
	if p.dirty != a.surface.bounds() {
		return false
	}
	if len(p.rects) == 8 {
		return true // one rectangle covering the surface
	}
	a.coverage.reset()
	for rest := p.rects; len(rest) > 0; rest = rest[8:] {
		a.coverage.mark(gfxRect(rest))
	}
	return a.coverage.covered == a.coverage.total
}

func hasIDR(nals [][]byte) bool {
	for _, nal := range nals {
		if nal[0]&31 == 5 {
			return true
		}
	}
	return false
}

const (
	maxAVCFailures   = 8
	avcFailureWindow = time.Minute
)

// recover replaces a failed decoder instead of ending the session. The
// surface keeps its last picture until the next IDR decodes.
func (a *surfaceAVC) recover(cause error) error {
	now := time.Now()
	recent := a.failures[:0]
	for _, at := range a.failures {
		if now.Sub(at) < avcFailureWindow {
			recent = append(recent, at)
		}
	}
	a.failures = append(recent, now)
	if len(a.failures) > maxAVCFailures {
		return cause
	}
	a.decoder.Close()
	d, err := a.backend.decoder(a.onFrame)
	if err != nil {
		return err
	}
	a.decoder, a.needIDR = d, true
	a.video, a.consecutive = false, 0 // the native picture is stale
	a.coverage.reset()
	if a.refresh != nil {
		a.refresh()
	}
	return nil
}

func (a *surfaceAVC) endFrame() {
	if a.cpuOnly {
		a.video = false
		a.consecutive = 0
		a.avcWritten, a.cpuWritten = false, false
		return
	}
	if a.cpuWritten {
		a.consecutive = 0
		a.coverage.reset()
	} else if a.avcWritten && a.fullPicture {
		if a.consecutive < 30 {
			a.consecutive++
		}
		if a.consecutive >= 30 {
			a.video = true
		}
	}
	a.avcWritten, a.cpuWritten = false, false
}

func (a *surfaceAVC) frame() video.Frame { a.mu.Lock(); defer a.mu.Unlock(); return a.last }

func (a *surfaceAVC) close() {
	a.decoder.Close() // native callbacks stop before retained state is released
	a.mu.Lock()
	a.backend.release(a.last.Buffer)
	a.last = video.Frame{}
	a.pending = avcPacket{}
	a.mu.Unlock()
	a.nals = nil
	a.coverage = pixelCoverage{}
}
