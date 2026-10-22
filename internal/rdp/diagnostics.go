package rdp

import (
	"sync/atomic"

	"github.com/dyike/mirage/internal/video"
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
}

type graphicsCounters struct{ values [17]atomic.Uint64 }

func (c *Client) GraphicsStats() GraphicsStats {
	v := &c.graphics.values
	return GraphicsStats{Version: uint32(v[0].Load()), CodecMask: uint32(v[1].Load()), SurfaceBytes: v[2].Load(), CacheBytes: v[3].Load(), CacheCapacity: v[4].Load(), ProgressiveBytes: v[5].Load(), OutputBytes: v[6].Load(), Surfaces: v[7].Load(), Decoders: v[8].Load(), NativeBuffers: v[9].Load(), HardwareDecoders: v[10].Load(), SoftwareDecoders: v[11].Load(), UnknownDecoders: v[12].Load(), NativeBufferBytes: v[13].Load(), BaseRTT: uint32(v[14].Load()), AverageRTT: uint32(v[15].Load()), Bandwidth: uint32(v[16].Load())}
}

// Called only by the protocol owner. Publishing scalar atomics avoids both
// locking the UI behind a decoder and allocating a snapshot every frame.
func (c *Client) publishGraphics() {
	g := c.gfx
	if g == nil {
		return
	}
	v := [17]uint64{uint64(g.neg.version), uint64(g.codecMask), g.surfaces.used, 0, 0, g.progressive.store.used, uint64(len(g.fb.Pix)), uint64(len(g.surfaces.items)), uint64(g.avcCount)}
	if g.cache != nil {
		v[3], v[4] = uint64(g.cache.used), uint64(len(g.cache.arena))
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
	for _, s := range g.surfaces.items {
		if s.avc == nil {
			continue
		}
		status := s.avc.decoder.Status()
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
	if c.activation != nil {
		a := &c.activation.autoDetect
		v[14], v[15], v[16] = uint64(a.baseRTT), uint64(a.averageRTT), uint64(a.bandwidth)
	}
	for i, n := range v {
		c.graphics.values[i].Store(n)
	}
}
