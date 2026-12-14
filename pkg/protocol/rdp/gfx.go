package rdp

import (
	"encoding/binary"
	"fmt"
	"image"
	"time"

	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/media/video"
)

// A 4K uncompressed surface exceeds 32 MiB. This bounds a decompressed
// channel message independently of the surface and bitmap-cache budgets.
const maxGFXMessage = 64 << 20

// gfxEngine is owned by the connection reader. The presentation/ACK worker
// only touches frameControl's atomic counters, never these pixels or maps.
// Every error is terminal: continuing after a skipped graphics operation
// would silently desynchronize the client's surfaces from the server.
type gfxEngine struct {
	cfg                     Config
	neg                     gfxNegotiation
	frames                  *frameControl
	zg                      zgDecoder
	planar                  planarDecoder
	clear                   clearDecoder
	rfx                     rfxDecoder
	progressive             progressiveDecoder
	avcBackend              avcBackend
	refresh                 func() // asks the server to repaint; may be nil
	avcCount                int
	codecMask               uint32
	encoding                uint32 // last successful wire codec + 1; zero is unknown
	outputVideo             video.Frame
	outputView              gfxBitmap // alias of fb pixels for native->CPU restoration
	outputDirty             image.Rectangle
	surfaces                surfaceStore
	cache                   *gfxCache
	mapHead, mapTail        *gfxSurface
	fb                      frame.Framebuffer
	dirty                   [1]image.Rectangle
	frameID                 uint32
	sourceTime              time.Time
	epoch                   uint64
	inFrame, failed, closed bool
}

func newGFXEngine(cfg Config, frames *frameControl) *gfxEngine {
	return &gfxEngine{cfg: cfg, frames: frames, neg: gfxNegotiation{avc: cfg.AVC}, zg: zgDecoder{limit: maxGFXMessage}, avcBackend: nativeAVCBackend{}}
}

// receive accepts a fully reassembled graphics DVC message. ZGFX history is
// channel-owned and survives all logical frames and ResetGraphics events.
func (g *gfxEngine) receive(data []byte) error {
	if g.closed || g.failed {
		return errGFX
	}
	plain, err := g.zg.decode(data)
	if err != nil {
		g.failed = true
		return err
	}
	return g.dispatch(plain)
}

// dispatch validates all PDU boundaries before exposing the exact sum of
// unexecuted pduLength fields to ACK writers. The current PDU is executing,
// so only subsequent PDUs count. No TLS or partial DVC bytes enter this sum.
func (g *gfxEngine) dispatch(data []byte) (err error) {
	if g.closed || g.failed {
		return errGFX
	}
	defer func() {
		if g.frames != nil {
			g.frames.queuedBytes.Store(0)
		}
		if err != nil {
			g.failed = true
		}
	}()
	for rest := data; len(rest) > 0; {
		_, rest, err = nextGFX(rest)
		if err != nil {
			return err
		}
	}
	if g.frames != nil {
		g.frames.queuedBytes.Store(uint64(len(data)))
	}
	for len(data) > 0 {
		pdu, rest, _ := nextGFX(data)
		if g.frames != nil {
			g.frames.queuedBytes.Store(uint64(len(rest)))
		}
		if err = g.execute(pdu); err != nil {
			return err
		}
		data = rest
	}
	return nil
}

func gfxRect(data []byte) image.Rectangle {
	le := binary.LittleEndian
	// Do not use image.Rect: it canonicalizes reversed rectangles, which
	// would convert a malformed wire rectangle into an accepted one.
	return image.Rectangle{Min: image.Pt(int(le.Uint16(data)), int(le.Uint16(data[2:]))), Max: image.Pt(int(le.Uint16(data[4:])), int(le.Uint16(data[6:])))}
}

func gfxPoint(data []byte) image.Point {
	return image.Pt(int(binary.LittleEndian.Uint16(data)), int(binary.LittleEndian.Uint16(data[2:])))
}

func (g *gfxEngine) execute(p gfxPDU) error {
	b, le := p.body, binary.LittleEndian
	if p.cmd == 0x13 {
		if err := g.neg.confirm(b); err != nil {
			return err
		}
		g.cache = newGFXCache(g.neg.flags)
		return nil
	}
	if g.neg.version == 0 {
		return &ProtocolError{"graphics command received before CAPS_CONFIRM"}
	}
	if (p.cmd == 1 || p.cmd == 2 || p.cmd >= 4 && p.cmd <= 7) && !g.inFrame {
		return &ProtocolError{"graphics drawing command received outside a logical frame"}
	}
	switch p.cmd {
	case 1:
		err := g.wireSurface(b)
		if err == nil {
			g.codecMask |= 1 << le.Uint16(b[2:])
			g.encoding = uint32(le.Uint16(b[2:])) + 1
		}
		return err
	case 2:
		err := g.wireProgressive(b)
		if err == nil {
			g.codecMask |= 1 << gfxCodecProgressive
			g.encoding = uint32(gfxCodecProgressive) + 1
		}
		return err
	case 3:
		if len(b) != 6 {
			return errGFX
		}
		if _, err := g.surfaces.get(le.Uint16(b)); err != nil {
			return err
		}
		return g.progressive.store.deleteContext(le.Uint16(b), le.Uint32(b[2:]))
	case 4:
		if len(b) < 8 || len(b)-8 != int(le.Uint16(b[6:]))*8 {
			return errGFX
		}
		s, err := g.surfaces.get(le.Uint16(b))
		if err != nil {
			return err
		}
		for rest := b[8:]; len(rest) > 0; rest = rest[8:] {
			if !s.contains(gfxRect(rest)) {
				return errBitmap
			}
		}
		if len(b) > 8 {
			if err := g.nonAVCWrite(s); err != nil {
				return err
			}
		}
		for rest := b[8:]; len(rest) > 0; rest = rest[8:] {
			r := gfxRect(rest)
			if err := s.fill(r, le.Uint32(b[2:])); err != nil {
				return err
			}
			s.dirty = s.dirty.Union(r)
		}
	case 5:
		if len(b) < 14 || len(b)-14 != int(le.Uint16(b[12:]))*4 {
			return errGFX
		}
		src, err := g.surfaces.get(le.Uint16(b))
		if err != nil {
			return err
		}
		dst, err := g.surfaces.get(le.Uint16(b[2:]))
		if err != nil {
			return err
		}
		if src.avc != nil {
			if err := src.avc.materialize(); err != nil {
				return err
			}
		}
		return g.copyPoints(dst, &src.gfxBitmap, gfxRect(b[4:]), b[14:])
	case 6:
		if len(b) != 20 {
			return errGFX
		}
		src, err := g.surfaces.get(le.Uint16(b))
		if err != nil {
			return err
		}
		if src.avc != nil {
			if err := src.avc.materialize(); err != nil {
				return err
			}
		}
		return g.cache.put(le.Uint16(b[10:]), le.Uint64(b[2:]), &src.gfxBitmap, gfxRect(b[12:]))
	case 7:
		if len(b) < 6 || len(b)-6 != int(le.Uint16(b[4:]))*4 {
			return errGFX
		}
		src, err := g.cache.get(le.Uint16(b))
		if err != nil {
			return err
		}
		dst, err := g.surfaces.get(le.Uint16(b[2:]))
		if err != nil {
			return err
		}
		return g.copyPoints(dst, &src, src.bounds(), b[6:])
	case 8:
		if len(b) != 2 {
			return errGFX
		}
		return g.cache.evict(le.Uint16(b))
	case 9:
		if len(b) != 7 {
			return errGFX
		}
		_, err := g.surfaces.create(le.Uint16(b), int(le.Uint16(b[2:])), int(le.Uint16(b[4:])), b[6])
		return err
	case 0xa:
		if len(b) != 2 {
			return errGFX
		}
		s, err := g.surfaces.get(le.Uint16(b))
		if err != nil {
			return err
		}
		g.unmap(s)
		if s.avc != nil {
			g.avcCount--
		}
		g.progressive.store.deleteSurface(s.id)
		return g.surfaces.remove(s.id)
	case 0xb:
		if len(b) != 8 || g.inFrame {
			return &ProtocolError{"invalid or nested graphics StartFrame"}
		}
		g.frameID, g.inFrame = le.Uint32(b[4:]), true
		g.sourceTime = frameSourceTime(le.Uint32(b), time.Now())
		g.epoch++
	case 0xc:
		if len(b) != 4 || !g.inFrame || le.Uint32(b) != g.frameID {
			return &ProtocolError{"graphics EndFrame does not match StartFrame"}
		}
		g.inFrame = false
		visible, err := g.compose()
		if err != nil {
			return err
		}
		if g.frames != nil {
			if visible {
				g.frames.submittedFrame()
			}
			return g.frames.acknowledge(g.frameID)
		}
	case 0xe:
		return g.reset(b)
	case 0xf:
		return g.mapOutput(b)
	default:
		return &ProtocolError{fmt.Sprintf("unsupported graphics command %#x", p.cmd)}
	}
	return nil
}

func (g *gfxEngine) wireProgressive(b []byte) error {
	if len(b) < 13 || uint64(binary.LittleEndian.Uint32(b[9:])) != uint64(len(b)-13) {
		return errGFX
	}
	le := binary.LittleEndian
	codec := le.Uint16(b[2:])
	if err := g.neg.codecAllowed(codec); err != nil {
		return err
	}
	if codec != gfxCodecProgressive {
		return &ProtocolError{"WireToSurface2 requires the Progressive codec"}
	}
	if b[8] != gfxFormatARGB && b[8] != gfxFormatXRGB {
		return errBitmap
	}
	s, err := g.surfaces.get(le.Uint16(b))
	if err != nil {
		return err
	}
	if err := g.nonAVCWrite(s); err != nil {
		return err
	}
	dirty, err := g.progressive.decode(&g.rfx, s.id, s.gfxBitmap, le.Uint32(b[4:]), g.epoch, b[13:])
	if err == nil {
		s.dirty = s.dirty.Union(dirty)
	}
	return err
}

func (g *gfxEngine) wireSurface(b []byte) error {
	if len(b) < 17 || uint64(binary.LittleEndian.Uint32(b[13:])) != uint64(len(b)-17) {
		return errGFX
	}
	le := binary.LittleEndian
	codec, format, r := le.Uint16(b[2:]), b[4], gfxRect(b[5:])
	if err := g.neg.codecAllowed(codec); err != nil {
		return err
	}
	s, err := g.surfaces.get(le.Uint16(b))
	if err != nil {
		return err
	}
	if !s.contains(r) || format != gfxFormatXRGB && format != gfxFormatARGB {
		return errBitmap
	}
	if codec == gfxCodecAVC420 {
		return g.wireAVC(s, r, b[17:])
	}
	if err := g.nonAVCWrite(s); err != nil {
		return err
	}
	// The per-command format can omit alpha even on an ARGB surface.
	target := s.gfxBitmap
	target.alpha = target.alpha && format == gfxFormatARGB
	switch codec {
	case gfxCodecRaw:
		err = target.raw(r, b[17:], format)
	case gfxCodecPlanar:
		err = g.planar.decode(&target, r, b[17:], false, false)
	case gfxCodecAlpha:
		err = decodeAlpha(&target, r, b[17:])
	case gfxCodecClear:
		err = g.clear.decode(&target, r, b[17:])
	case gfxCodecRemoteFX:
		err = g.rfx.decode(target, r, b[17:])
	default:
		err = &ProtocolError{fmt.Sprintf("graphics codec %#x is not valid in WireToSurface1", codec)}
	}
	if err == nil {
		s.dirty = s.dirty.Union(r)
	}
	return err
}

func (g *gfxEngine) copyPoints(dst *gfxSurface, src *gfxBitmap, r image.Rectangle, points []byte) error {
	if !src.contains(r) {
		return errBitmap
	}
	for rest := points; len(rest) > 0; rest = rest[4:] {
		at := gfxPoint(rest)
		if !dst.contains(image.Rectangle{Min: at, Max: at.Add(r.Size())}) {
			return errBitmap
		}
	}
	if len(points) > 0 {
		if err := g.nonAVCWrite(dst); err != nil {
			return err
		}
	}
	for rest := points; len(rest) > 0; rest = rest[4:] {
		at := gfxPoint(rest)
		if err := dst.copyFrom(src, r, at); err != nil {
			return err
		}
		dst.dirty = dst.dirty.Union(image.Rectangle{Min: at, Max: at.Add(r.Size())})
	}
	return nil
}

func (g *gfxEngine) unmap(s *gfxSurface) {
	if !s.mapped {
		return
	}
	if s.mapPrev != nil {
		s.mapPrev.mapNext = s.mapNext
	} else {
		g.mapHead = s.mapNext
	}
	if s.mapNext != nil {
		s.mapNext.mapPrev = s.mapPrev
	} else {
		g.mapTail = s.mapPrev
	}
	s.mapped, s.mapPrev, s.mapNext = false, nil, nil
}

func (g *gfxEngine) mapOutput(b []byte) error {
	if len(b) != 12 || binary.LittleEndian.Uint16(b[2:]) != 0 {
		return errGFX
	}
	s, err := g.surfaces.get(binary.LittleEndian.Uint16(b))
	if err != nil {
		return err
	}
	x, y := binary.LittleEndian.Uint32(b[4:]), binary.LittleEndian.Uint32(b[8:])
	if uint64(x) >= uint64(g.fb.W) || uint64(y) >= uint64(g.fb.H) {
		return &ProtocolError{"graphics mapping origin is outside the output buffer"}
	}
	g.unmap(s)
	s.origin, s.mapped, s.mapPrev = image.Pt(int(x), int(y)), true, g.mapTail
	if g.mapTail != nil {
		g.mapTail.mapNext = s
	} else {
		g.mapHead = s
	}
	g.mapTail = s
	s.dirty = s.bounds()
	return nil
}

func (g *gfxEngine) reset(b []byte) error {
	if len(b) != 332 {
		return errGFX
	}
	le := binary.LittleEndian
	w, h, count := le.Uint32(b), le.Uint32(b[4:]), le.Uint32(b[8:])
	if w == 0 || h == 0 || w > 32766 || h > 32766 || count > 16 || uint64(w)*uint64(h)*4 > defaultSurfaceBudget {
		return &ProtocolError{"invalid graphics output dimensions or output memory limit exceeded"}
	}
	// Monitor definitions are bounded above and ignored until multi-monitor
	// placement is exposed by session. Padding contents MUST be ignored.
	g.releaseOutputVideo()
	if g.cfg.FramebufferLock != nil {
		g.cfg.FramebufferLock.Lock()
	}
	g.fb.Resize(int(w), int(h))
	g.outputView = gfxBitmap{w: int(w), h: int(h), pix: g.fb.Pix}
	g.outputDirty = g.fb.Bounds()
	for i := 3; i < len(g.fb.Pix); i += 4 {
		g.fb.Pix[i] = 255
	}
	if g.cfg.OnPixels != nil {
		g.cfg.OnPixels(&g.fb, g.fb.Bounds())
	}
	if g.cfg.FramebufferLock != nil {
		g.cfg.FramebufferLock.Unlock()
	}
	for s := g.mapHead; s != nil; s = s.mapNext {
		s.dirty = s.bounds()
	}
	if g.cfg.OnResize != nil {
		g.cfg.OnResize(int(w), int(h))
	}
	return nil
}

// compose selects the native or CPU path. Surface coordinates stay BGRA;
// only clipped
// dirty output rectangles are copied and converted to the shared RGBA buffer.
// All picture callbacks return before EndFrame advances SubmittedFrames.
func (g *gfxEngine) compose() (bool, error) {
	for _, s := range g.surfaces.items {
		if s.avc != nil {
			s.avc.endFrame()
		}
	}
	if s := g.mapHead; s != nil && g.canVideo(s) && s.avc != nil && s.avc.video {
		if s.dirty.Empty() && g.outputDirty.Empty() {
			return false, nil
		}
		f := s.avc.frame()
		g.avcBackend.retain(f.Buffer)
		g.releaseOutputVideo()
		g.outputVideo = f
		f.SurfaceSize, f.W, f.H = image.Pt(f.W, f.H), g.fb.W, g.fb.H
		f.Timing = frame.Timing{Source: g.sourceTime}
		s.dirty, g.outputDirty = image.Rectangle{}, image.Rectangle{}
		g.cfg.OnVideoFrame(f)
		return true, nil
	}
	if err := g.restoreOutputVideo(); err != nil {
		return false, err
	}
	for s := g.mapHead; s != nil; s = s.mapNext {
		if s.avc != nil {
			if err := s.avc.materialize(); err != nil {
				return false, err
			}
		}
	}
	changed := g.outputDirty
	g.outputDirty = image.Rectangle{}
	if g.cfg.FramebufferLock != nil {
		g.cfg.FramebufferLock.Lock()
	}
	for s := g.mapHead; s != nil; s = s.mapNext {
		r := s.dirty.Add(s.origin).Intersect(g.fb.Bounds())
		s.dirty = image.Rectangle{}
		if r.Empty() {
			continue
		}
		for y := r.Min.Y; y < r.Max.Y; y++ {
			src := s.pix[((y-s.origin.Y)*s.w+r.Min.X-s.origin.X)*4:][:r.Dx()*4]
			dst := g.fb.Pix[(y*g.fb.W+r.Min.X)*4:][:r.Dx()*4]
			for x := 0; x < len(dst); x += 4 {
				dst[x], dst[x+1], dst[x+2], dst[x+3] = src[x+2], src[x+1], src[x], 255
			}
		}
		changed = changed.Union(r)
	}
	if !changed.Empty() && g.cfg.OnPixels != nil {
		g.cfg.OnPixels(&g.fb, changed)
	}
	if g.cfg.FramebufferLock != nil {
		g.cfg.FramebufferLock.Unlock()
	}
	if !changed.Empty() && g.cfg.OnUpdate != nil {
		g.fb.Timing = frame.Timing{Source: g.sourceTime}
		g.dirty[0] = changed
		g.cfg.OnUpdate(&g.fb, g.dirty[:])
		return true, nil
	}
	return false, nil
}

func (g *gfxEngine) nonAVCWrite(s *gfxSurface) error {
	if s.avc != nil {
		return s.avc.nonAVCWrite()
	}
	return nil
}

func (g *gfxEngine) canVideo(s *gfxSurface) bool {
	return g.cfg.OnVideoFrame != nil && g.mapHead == s && s.mapNext == nil && s.origin == (image.Point{}) &&
		g.fb.W > 0 && g.fb.H > 0 && s.w >= g.fb.W && s.h >= g.fb.H
}

func (g *gfxEngine) wireAVC(s *gfxSurface, bounds image.Rectangle, data []byte) error {
	p, err := parseAVC(data, s.bounds(), bounds)
	if err != nil {
		return err
	}
	if s.avc == nil {
		if g.avcCount >= 16 {
			return &ProtocolError{"too many concurrent native AVC surface decoders"}
		}
		a, err := newSurfaceAVC(s, g.avcBackend)
		if err != nil {
			return err
		}
		a.refresh = g.refresh
		s.avc = a
		g.avcCount++
	}
	if err := s.avc.decode(p, s.avc.video && g.canVideo(s)); err != nil {
		return err
	}
	s.dirty = s.dirty.Union(p.dirty)
	return nil
}

func (g *gfxEngine) releaseOutputVideo() {
	g.avcBackend.release(g.outputVideo.Buffer)
	g.outputVideo = video.Frame{}
}

// The CPU output may be several native-only frames behind. Retaining the
// last submitted native buffer lets deletion/remapping restore the actual
// prior output even after the surface decoder advances or is destroyed.
func (g *gfxEngine) restoreOutputVideo() error {
	if g.outputVideo.Buffer == 0 {
		return nil
	}
	if g.cfg.FramebufferLock != nil {
		g.cfg.FramebufferLock.Lock()
	}
	err := g.avcBackend.copy(g.outputVideo.Buffer, &g.outputView)
	if err == nil {
		for i := 0; i < len(g.fb.Pix); i += 4 {
			g.fb.Pix[i], g.fb.Pix[i+2], g.fb.Pix[i+3] = g.fb.Pix[i+2], g.fb.Pix[i], 255
		}
		if g.cfg.OnPixels != nil {
			g.cfg.OnPixels(&g.fb, g.fb.Bounds())
		}
	}
	if g.cfg.FramebufferLock != nil {
		g.cfg.FramebufferLock.Unlock()
	}
	if err != nil {
		return err
	}
	g.releaseOutputVideo()
	g.outputDirty = g.fb.Bounds()
	return nil
}

// close runs on the graphics owner after dispatch has stopped. It is not
// called concurrently from the UI, and does not reset presentation counters.
func (g *gfxEngine) close() {
	if g.closed {
		return
	}
	g.closed = true
	// The UI normally asks for a thumbnail after Client.Run returns, but the
	// graphics owner is torn down before then. Materialize a zero-copy AVC
	// picture once and let the caller detach the final pixels before clearing
	// the shared framebuffer below.
	_ = g.restoreOutputVideo()
	if g.cfg.OnSnapshot != nil && !g.fb.Bounds().Empty() {
		if g.cfg.FramebufferLock != nil {
			g.cfg.FramebufferLock.Lock()
		}
		g.cfg.OnSnapshot(&g.fb)
		if g.cfg.FramebufferLock != nil {
			g.cfg.FramebufferLock.Unlock()
		}
	}
	g.releaseOutputVideo()
	if g.frames != nil {
		g.frames.queuedBytes.Store(0)
	}
	g.surfaces.clear()
	g.avcCount = 0
	if g.cache != nil {
		g.cache.close()
		g.cache = nil
	}
	g.mapHead, g.mapTail = nil, nil
	g.zg = zgDecoder{}
	g.planar = planarDecoder{}
	g.clear = clearDecoder{}
	g.rfx.close()
	g.progressive.close()
	if g.cfg.FramebufferLock != nil {
		g.cfg.FramebufferLock.Lock()
	}
	g.fb = frame.Framebuffer{}
	g.outputView = gfxBitmap{}
	if g.cfg.FramebufferLock != nil {
		g.cfg.FramebufferLock.Unlock()
	}
}
