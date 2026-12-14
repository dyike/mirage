package rdp

import (
	"sync/atomic"

	"github.com/dyike/mirage/pkg/media/video"
)

// GraphicsStats is a concurrent diagnostic snapshot. Native counts cover
// buffers explicitly retained by Mirage, excluding UI-owned references and
// VideoToolbox's private reference/pool memory, which cannot be measured
// through this API. Bytes describe row storage, not total native heap use.
type GraphicsStats struct {
	Version, CodecMask                                                                     uint32
	SurfaceBytes, CacheBytes, CacheCapacity, ProgressiveBytes, OutputBytes                 uint64
	Surfaces, Decoders, NativeBuffers, HardwareDecoders, SoftwareDecoders, UnknownDecoders uint64
	NativeBufferBytes                                                                      uint64
	BaseRTT, AverageRTT, Bandwidth                                                         uint32
	Video                                                                                  video.DecoderStatus
	AVCUnavailable                                                                         string
	Encoding                                                                               string
}

type graphicsCounters struct {
	values  [18]atomic.Uint64
	decoder atomic.Pointer[video.DecoderStatus]
}

func (c *Client) GraphicsStats() GraphicsStats {
	s := c.graphicsStats()
	if status := c.graphics.decoder.Load(); status != nil {
		s.Video = *status
	}
	s.AVCUnavailable = c.avcUnavailable
	return s
}

func (c *Client) graphicsStats() GraphicsStats {
	v := &c.graphics.values
	return GraphicsStats{Version: uint32(v[0].Load()), CodecMask: uint32(v[1].Load()), SurfaceBytes: v[2].Load(), CacheBytes: v[3].Load(), CacheCapacity: v[4].Load(), ProgressiveBytes: v[5].Load(), OutputBytes: v[6].Load(), Surfaces: v[7].Load(), Decoders: v[8].Load(), NativeBuffers: v[9].Load(), HardwareDecoders: v[10].Load(), SoftwareDecoders: v[11].Load(), UnknownDecoders: v[12].Load(), NativeBufferBytes: v[13].Load(), BaseRTT: uint32(v[14].Load()), AverageRTT: uint32(v[15].Load()), Bandwidth: uint32(v[16].Load()), Encoding: graphicsEncoding(v[17].Load())}
}

func graphicsEncoding(code uint64) string {
	if code == 0 {
		return ""
	}
	switch uint16(code - 1) {
	case gfxCodecRaw:
		return "Raw"
	case gfxCodecRemoteFX:
		return "RemoteFX"
	case gfxCodecClear:
		return "ClearCodec"
	case gfxCodecProgressive:
		return "Progressive"
	case gfxCodecPlanar:
		return "Planar"
	case gfxCodecAVC420:
		return "H.264"
	case gfxCodecAlpha:
		return "Alpha"
	case gfxCodecAVC444, gfxCodecAVC444v2:
		return "H.264 4:4:4"
	case classicCodecInterleaved:
		return "Interleaved RLE"
	}
	return ""
}

// Called only by the protocol owner. Publishing scalar atomics avoids both
// locking the UI behind a decoder and allocating a snapshot every frame.
func (c *Client) publishGraphics() {
	g := c.gfx
	if g == nil {
		return
	}
	v := [18]uint64{uint64(g.neg.version), uint64(g.codecMask), g.surfaces.used, 0, 0, g.progressive.store.used, uint64(len(g.fb.Pix)), uint64(len(g.surfaces.items)), uint64(g.avcCount)}
	v[17] = uint64(g.encoding)
	if g.cache != nil {
		v[3], v[4] = uint64(g.cache.used), uint64(g.cache.limit)
	}
	var buffers [17]uintptr
	count := 0
	add := func(f video.Frame) {
		if f.Buffer == 0 {
			return
		}
		for _, b := range buffers[:count] {
			if b == f.Buffer {
				return
			}
		}
		if count < len(buffers) {
			buffers[count] = f.Buffer
			count++
		}
		v[9]++
		v[13] += uint64(f.Stride) * uint64(max(f.H, f.SurfaceSize.Y))
	}
	var decoderStatus video.DecoderStatus
	for _, s := range g.surfaces.items {
		if s.avc == nil {
			continue
		}
		status := s.avc.decoder.Status()
		status.OutputTimeMS = 0 // Keep publication allocation-free between state changes.
		status.ConversionTimeMS = 0
		if decoderStatus.Codec == "" || status.HardwareKnown && status.Hardware {
			decoderStatus = status
		}
		if !status.HardwareKnown {
			v[12]++
		} else if status.Hardware {
			v[10]++
		} else {
			v[11]++
		}
		s.avc.mu.Lock()
		add(s.avc.last)
		s.avc.mu.Unlock()
	}
	add(g.outputVideo)
	old := c.graphics.decoder.Load()
	if old == nil && decoderStatus != (video.DecoderStatus{}) || old != nil && *old != decoderStatus {
		published := decoderStatus
		c.graphics.decoder.Store(&published)
	}
	if c.activation != nil {
		a := &c.activation.autoDetect
		v[14], v[15], v[16] = uint64(a.baseRTT), uint64(a.averageRTT), uint64(a.bandwidth)
	}
	for i, n := range v {
		c.graphics.values[i].Store(n)
	}
}
