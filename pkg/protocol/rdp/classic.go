package rdp

import (
	"encoding/binary"
	"image"
	"image/color"

	"github.com/dyike/mirage/pkg/media/frame"
)

// Diagnostic-only codec ID; it is never advertised on the GFX wire.
const classicCodecInterleaved uint16 = 0xffff

// classicOutput shares the final RGBA framebuffer with RDPGFX. GDI orders
// are disabled; servers may still send legacy bitmaps and pointer updates.
type classicOutput struct {
	g       *gfxEngine
	planar  planarDecoder
	pointer pointerDecoder
	palette [256]color.RGBA
	scratch []byte
	packed  []byte
	bitmap  gfxBitmap
	dirty   [1]image.Rectangle
}

func newClassicOutput(g *gfxEngine) *classicOutput {
	c := &classicOutput{g: g}
	c.pointer.palette = &c.palette
	c.pointer.onCursor = g.cfg.OnCursor
	for i := range c.palette {
		c.palette[i] = color.RGBA{byte(i), byte(i), byte(i), 255}
	}
	return c
}

func (c *classicOutput) paletteUpdate(data []byte) error {
	if len(data) < 6 {
		return errBitmap
	}
	n := int(binary.LittleEndian.Uint32(data[2:]))
	if n < 1 || n > 256 || len(data) != 6+n*3 {
		return errBitmap
	}
	for i := range n {
		c.palette[i] = color.RGBA{data[6+i*3], data[7+i*3], data[8+i*3], 255}
	}
	return nil
}

func (c *classicOutput) resize(w, h int) error {
	var body [332]byte
	binary.LittleEndian.PutUint32(body[:], uint32(w))
	binary.LittleEndian.PutUint32(body[4:], uint32(h))
	return c.g.reset(body[:])
}

func (c *classicOutput) fast(code byte, data []byte) error {
	switch code {
	case 0:
		if len(data) == 2 && binary.LittleEndian.Uint16(data) == 0 {
			return nil
		}
		return &ProtocolError{"server sent primary drawing orders although all order support was disabled"}
	case 1:
		if len(data) < 2 || binary.LittleEndian.Uint16(data) != 1 {
			return errBitmap
		}
		return c.bitmaps(data[2:])
	case 2:
		if len(data) < 2 || binary.LittleEndian.Uint16(data) != 2 {
			return errBitmap
		}
		return c.paletteUpdate(data[2:])
	case 3:
		if len(data) != 0 {
			return errBitmap
		}
		return nil
	case 5, 6, 8, 9, 10, 11:
		return c.pointer.fast(code, data)
	default:
		return &ProtocolError{"server sent an unadvertised fast-path update type"}
	}
}

func (c *classicOutput) slow(data []byte) error {
	if len(data) < 2 {
		return errBitmap
	}
	typ := binary.LittleEndian.Uint16(data)
	data = data[2:]
	switch typ {
	case 0:
		if len(data) == 6 && binary.LittleEndian.Uint16(data[2:]) == 0 {
			return nil
		}
		return &ProtocolError{"server sent disabled drawing orders"}
	case 1:
		return c.bitmaps(data)
	case 2:
		return c.paletteUpdate(data)
	case 3:
		if len(data) != 2 {
			return errBitmap
		}
		return nil
	default:
		return errBitmap
	}
}

func (c *classicOutput) bitmaps(data []byte) error {
	if len(data) < 2 {
		return errBitmap
	}
	n := int(binary.LittleEndian.Uint16(data))
	data = data[2:]
	// All lengths/rectangles are checked before any bitmap mutates output.
	remaining := data
	for range n {
		if len(remaining) < 18 {
			return errBitmap
		}
		length := int(binary.LittleEndian.Uint16(remaining[16:]))
		if length > len(remaining)-18 {
			return errBitmap
		}
		if _, _, _, _, err := c.bitmapHeader(remaining[:18]); err != nil {
			return err
		}
		remaining = remaining[18+length:]
	}
	if len(remaining) != 0 {
		return errBitmap
	}
	var dirty image.Rectangle
	var encoding uint32
	for range n {
		r, w, h, depth, _ := c.bitmapHeader(data[:18])
		flags := binary.LittleEndian.Uint16(data[14:])
		length := int(binary.LittleEndian.Uint16(data[16:]))
		payload := data[18 : 18+length]
		data = data[18+length:]
		if cap(c.scratch) < w*h*4 {
			c.scratch = make([]byte, w*h*4)
		}
		c.scratch = c.scratch[:w*h*4]
		c.bitmap = gfxBitmap{w: w, h: h, pix: c.scratch}
		if flags&1 != 0 {
			if flags&0x400 == 0 {
				if len(payload) < 8 || binary.LittleEndian.Uint16(payload) != 0 || int(binary.LittleEndian.Uint16(payload[2:])) != len(payload)-8 {
					return errBitmap
				}
				payload = payload[8:]
			}
			if depth == 32 {
				if err := c.planar.decode(&c.bitmap, c.bitmap.bounds(), payload, true, false); err != nil {
					return err
				}
				encoding = uint32(gfxCodecPlanar) + 1
			} else {
				bpp := (depth + 7) / 8
				if cap(c.packed) < w*h*bpp {
					c.packed = make([]byte, w*h*bpp)
				}
				c.packed = c.packed[:w*h*bpp]
				if err := decodeInterleaved(payload, c.packed, w, h, depth); err != nil {
					return err
				}
				c.unpack(c.packed, w*bpp, depth)
				encoding = uint32(classicCodecInterleaved) + 1
			}
		} else {
			stride := ((w * ((depth + 7) / 8)) + 3) &^ 3
			if len(payload) != stride*h {
				return errBitmap
			}
			c.unpack(payload, stride, depth)
			encoding = uint32(gfxCodecRaw) + 1
		}
		if err := c.g.restoreOutputVideo(); err != nil {
			return err
		}
		if c.g.cfg.FramebufferLock != nil {
			c.g.cfg.FramebufferLock.Lock()
		}
		for y := range r.Dy() {
			for x := range r.Dx() {
				s, d := (y*w+x)*4, ((y+r.Min.Y)*c.g.fb.W+x+r.Min.X)*4
				c.g.fb.Pix[d], c.g.fb.Pix[d+1], c.g.fb.Pix[d+2], c.g.fb.Pix[d+3] = c.scratch[s+2], c.scratch[s+1], c.scratch[s], 255
			}
		}
		if c.g.cfg.OnPixels != nil {
			c.g.cfg.OnPixels(&c.g.fb, r)
		}
		if c.g.cfg.FramebufferLock != nil {
			c.g.cfg.FramebufferLock.Unlock()
		}
		dirty = dirty.Union(r)
	}
	if !dirty.Empty() {
		c.g.encoding = encoding
	}
	if !dirty.Empty() && c.g.cfg.OnUpdate != nil {
		c.dirty[0] = dirty
		c.g.fb.Timing = frame.Timing{}
		c.g.cfg.OnUpdate(&c.g.fb, c.dirty[:])
		if c.g.frames != nil {
			c.g.frames.submittedFrame()
		}
	}
	return nil
}

func (c *classicOutput) unpack(data []byte, stride, depth int) {
	for y := range c.bitmap.h {
		for x := range c.bitmap.w {
			v := packedColor(data[(c.bitmap.h-1-y)*stride:], x, depth, &c.palette)
			i := (y*c.bitmap.w + x) * 4
			c.scratch[i], c.scratch[i+1], c.scratch[i+2], c.scratch[i+3] = v.B, v.G, v.R, 255
		}
	}
}

func (c *classicOutput) bitmapHeader(data []byte) (r image.Rectangle, w, h, depth int, err error) {
	le := binary.LittleEndian
	r = image.Rectangle{Min: image.Pt(int(le.Uint16(data)), int(le.Uint16(data[2:]))), Max: image.Pt(int(le.Uint16(data[4:]))+1, int(le.Uint16(data[6:]))+1)}
	w, h, depth = int(le.Uint16(data[8:])), int(le.Uint16(data[10:])), int(le.Uint16(data[12:]))
	flags := le.Uint16(data[14:])
	if r.Empty() || !r.In(c.g.fb.Bounds()) || w < r.Dx() || h < r.Dy() || uint64(w)*uint64(h)*4 > 32<<20 || (depth != 8 && depth != 15 && depth != 16 && depth != 24 && depth != 32) || flags&^0x401 != 0 {
		err = errBitmap
	}
	return
}
