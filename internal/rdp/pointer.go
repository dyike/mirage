package rdp

import (
	"encoding/binary"
	"image"
	"image/color"
)

var errPointer = &ProtocolError{"invalid pointer update or unpopulated pointer cache entry"}

type pointerImage struct {
	image *image.RGBA
	hot   image.Point
}

// Pointer capabilities advertise 25 slots and no large pointer support.
// Cached images are immutable once passed to UI callbacks; overwrites get
// fresh storage so a pending UI draw cannot race a protocol cache update.
type pointerDecoder struct {
	cache    [25]pointerImage
	palette  *[256]color.RGBA
	onCursor func(*image.RGBA, image.Point)
}

func (p *pointerDecoder) emit(v pointerImage) {
	if p.onCursor != nil {
		p.onCursor(v.image, v.hot)
	}
}

func (p *pointerDecoder) cached(data []byte) error {
	if len(data) != 2 {
		return errPointer
	}
	n := int(binary.LittleEndian.Uint16(data))
	if n >= len(p.cache) || p.cache[n].image == nil {
		return errPointer
	}
	p.emit(p.cache[n])
	return nil
}

func (p *pointerDecoder) system(typ uint32) error {
	switch typ {
	case 0:
		// An empty RGBA denotes a hidden remote cursor; nil selects the
		// UI's normal local pointer, used for SYSPTR_DEFAULT below.
		p.emit(pointerImage{image: &image.RGBA{}})
	case 0x7f00:
		p.emit(pointerImage{})
	default:
		return errPointer
	}
	return nil
}

func packedColor(data []byte, x, depth int, palette *[256]color.RGBA) color.RGBA {
	switch depth {
	case 1:
		v := byte(0)
		if data[x>>3]&(0x80>>uint(x&7)) != 0 {
			v = 255
		}
		return color.RGBA{v, v, v, 255}
	case 4:
		v := data[x>>1]
		if x&1 == 0 {
			v >>= 4
		}
		if palette != nil {
			return palette[v&15]
		}
	case 8:
		if palette != nil {
			return palette[data[x]]
		}
	case 15, 16:
		v := binary.LittleEndian.Uint16(data[x*2:])
		r, g, b := byte(v>>10&31), byte(v>>5&31), byte(v&31)
		if depth == 16 {
			r = byte(v >> 11 & 31)
			g = byte(v >> 5 & 63)
			g = g<<2 | g>>4
		} else {
			g = g<<3 | g>>2
		}
		return color.RGBA{r<<3 | r>>2, g, b<<3 | b>>2, 255}
	case 24:
		i := x * 3
		return color.RGBA{data[i+2], data[i+1], data[i], 255}
	case 32:
		i := x * 4
		return color.RGBA{data[i+2], data[i+1], data[i], data[i+3]}
	}
	return color.RGBA{A: 255}
}

func (p *pointerDecoder) color(data []byte, depth int) error {
	if len(data) < 14 || (depth != 1 && depth != 4 && depth != 8 && depth != 15 && depth != 16 && depth != 24 && depth != 32) {
		return errPointer
	}
	le := binary.LittleEndian
	slot := int(le.Uint16(data))
	hot := image.Pt(int(le.Uint16(data[2:])), int(le.Uint16(data[4:])))
	w, h := int(le.Uint16(data[6:])), int(le.Uint16(data[8:]))
	an, xn := int(le.Uint16(data[10:])), int(le.Uint16(data[12:]))
	xstride := (w*depth + 15) / 16 * 2
	if depth == 15 {
		xstride = (w*2 + 1) &^ 1
	}
	astride := (w + 15) / 16 * 2
	if slot >= len(p.cache) || w <= 0 || h <= 0 || w > 32 || h > 32 || hot.X >= w || hot.Y >= h || xn != xstride*h || (an != astride*h && !(depth == 32 && an == 0)) || (len(data) != 14+xn+an && len(data) != 15+xn+an) {
		return errPointer
	}
	if (depth == 4 || depth == 8) && p.palette == nil {
		return errPointer
	}
	xor, and := data[14:14+xn], data[14+xn:14+xn+an]
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := packedColor(xor[(h-1-y)*xstride:], x, depth, p.palette)
			if depth != 32 && and[(h-1-y)*astride+x/8]&(0x80>>uint(x&7)) != 0 {
				// Destination inversion (AND=1, XOR!=0) has no representation
				// in the shared RGBA cursor API. Approximate with opaque XOR;
				// transparent pixels (XOR=0) remain exact.
				if c.R == 0 && c.G == 0 && c.B == 0 {
					c = color.RGBA{}
				}
			}
			// image.RGBA stores premultiplied channels.
			if depth == 32 {
				c.R = byte(uint16(c.R) * uint16(c.A) / 255)
				c.G = byte(uint16(c.G) * uint16(c.A) / 255)
				c.B = byte(uint16(c.B) * uint16(c.A) / 255)
			}
			img.SetRGBA(x, y, c)
		}
	}
	v := pointerImage{img, hot}
	p.cache[slot] = v
	p.emit(v)
	return nil
}

func (p *pointerDecoder) fast(code byte, data []byte) error {
	switch code {
	case 5, 6:
		if len(data) != 0 {
			return errPointer
		}
		if code == 5 {
			return p.system(0)
		}
		return p.system(0x7f00)
	case 8:
		if len(data) != 4 {
			return errPointer
		}
		return nil // UI owns local pointer position
	case 9:
		return p.color(data, 24)
	case 10:
		return p.cached(data)
	case 11:
		if len(data) < 2 {
			return errPointer
		}
		return p.color(data[2:], int(binary.LittleEndian.Uint16(data)))
	default:
		return errPointer
	}
}

func (p *pointerDecoder) slow(data []byte) error {
	if len(data) < 4 {
		return errPointer
	}
	typ := binary.LittleEndian.Uint16(data)
	data = data[4:]
	switch typ {
	case 1:
		if len(data) != 4 {
			return errPointer
		}
		return p.system(binary.LittleEndian.Uint32(data))
	case 3:
		return p.fast(8, data)
	case 6:
		return p.fast(9, data)
	case 7:
		return p.fast(10, data)
	case 8:
		return p.fast(11, data)
	default:
		return errPointer
	}
}
