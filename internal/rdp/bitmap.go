package rdp

import (
	"encoding/binary"
	"image"
)

const (
	gfxFormatXRGB        byte   = 0x20
	gfxFormatARGB        byte   = 0x21
	defaultSurfaceBudget uint64 = 256 << 20
)

var errBitmap = &ProtocolError{"invalid graphics bitmap dimensions, format or rectangle"}

// gfxBitmap stores top-down, tightly packed BGRA pixels, matching GFX and
// the CPU view of VideoToolbox frames. Alpha is meaningful only for ARGB.
// The final shared frame.Framebuffer is RGBA; conversion belongs to compose.
type gfxBitmap struct {
	w, h  int
	pix   []byte
	alpha bool
}

func (b *gfxBitmap) bounds() image.Rectangle { return image.Rect(0, 0, b.w, b.h) }

func (b *gfxBitmap) contains(r image.Rectangle) bool {
	if b == nil {
		return false
	}
	return !r.Empty() && r.Min.X >= 0 && r.Min.Y >= 0 && r.Max.X <= b.w && r.Max.Y <= b.h &&
		b.w > 0 && b.h > 0 && uint64(b.w)*uint64(b.h)*4 == uint64(len(b.pix))
}

func (b *gfxBitmap) fill(r image.Rectangle, color uint32) error {
	if !b.contains(r) {
		return errBitmap
	}
	if !b.alpha {
		color |= 0xff000000
	}
	stride := b.w * 4
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := b.pix[y*stride+r.Min.X*4 : y*stride+r.Max.X*4]
		for x := 0; x < len(row); x += 4 {
			binary.LittleEndian.PutUint32(row[x:], color)
		}
	}
	return nil
}

func (b *gfxBitmap) raw(r image.Rectangle, data []byte, format byte) error {
	if !b.contains(r) || (format != gfxFormatXRGB && format != gfxFormatARGB) || uint64(len(data)) != uint64(r.Dx())*uint64(r.Dy())*4 {
		return errBitmap
	}
	rowBytes := r.Dx() * 4
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := b.pix[(y*b.w+r.Min.X)*4:][:rowBytes]
		copy(row, data[:rowBytes])
		data = data[rowBytes:]
		if !b.alpha || format == gfxFormatXRGB {
			for i := 3; i < len(row); i += 4 {
				row[i] = 255
			}
		}
	}
	return nil
}

func (b *gfxBitmap) copyFrom(src *gfxBitmap, r image.Rectangle, at image.Point) error {
	to := image.Rectangle{Min: at, Max: at.Add(r.Size())}
	if !src.contains(r) || !b.contains(to) {
		return errBitmap
	}
	first, last, step := 0, r.Dy(), 1
	if &b.pix[0] == &src.pix[0] && at.Y > r.Min.Y {
		first, last, step = r.Dy()-1, -1, -1
	}
	rowBytes := r.Dx() * 4
	for y := first; y != last; y += step {
		dst := b.pix[((at.Y+y)*b.w+at.X)*4:][:rowBytes]
		source := src.pix[((r.Min.Y+y)*src.w+r.Min.X)*4:][:rowBytes]
		copy(dst, source)
		if !b.alpha || !src.alpha {
			for i := 3; i < len(dst); i += 4 {
				dst[i] = 255
			}
		}
	}
	return nil
}

type gfxSurface struct {
	gfxBitmap
	avc              *surfaceAVC
	id               uint16
	dirty            image.Rectangle
	mapped           bool
	origin           image.Point
	mapPrev, mapNext *gfxSurface
}

type surfaceStore struct {
	items       map[uint16]*gfxSurface
	used, limit uint64
}

func (s *surfaceStore) create(id uint16, w, h int, format byte) (*gfxSurface, error) {
	if s.limit == 0 {
		s.limit = defaultSurfaceBudget
	}
	if w <= 0 || h <= 0 || w > 65535 || h > 65535 || (format != gfxFormatXRGB && format != gfxFormatARGB) {
		return nil, errBitmap
	}
	if s.items[id] != nil {
		return nil, &ProtocolError{"duplicate graphics surface ID"}
	}
	n := uint64(w) * uint64(h) * 4
	if s.used > s.limit || n > s.limit-s.used {
		return nil, &ProtocolError{"remote graphics memory exceeds the client surface limit"}
	}
	if s.items == nil {
		s.items = make(map[uint16]*gfxSurface)
	}
	surface := &gfxSurface{gfxBitmap: gfxBitmap{w: w, h: h, pix: make([]byte, int(n)), alpha: format == gfxFormatARGB}, id: id}
	if !surface.alpha {
		for i := 3; i < len(surface.pix); i += 4 {
			surface.pix[i] = 255
		}
	}
	s.items[id] = surface
	s.used += n
	return surface, nil
}

func (s *surfaceStore) get(id uint16) (*gfxSurface, error) {
	if surface := s.items[id]; surface != nil {
		return surface, nil
	}
	return nil, &ProtocolError{"server referenced a missing graphics surface"}
}

func (s *surfaceStore) remove(id uint16) error {
	surface, err := s.get(id)
	if err != nil {
		return err
	}
	s.used -= uint64(len(surface.pix))
	if surface.avc != nil {
		surface.avc.close()
		surface.avc = nil
	}
	surface.pix = nil
	delete(s.items, id)
	return nil
}

func (s *surfaceStore) clear() {
	for _, surface := range s.items {
		if surface.avc != nil {
			surface.avc.close()
			surface.avc = nil
		}
		surface.pix = nil
	}
	clear(s.items)
	s.used = 0
}
