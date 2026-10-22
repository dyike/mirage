package rdp

import (
	"encoding/binary"
	"image"
	"math/bits"
)

var errClear = &ProtocolError{"invalid ClearCodec bitmap stream or cache reference"}

type clearGlyph struct {
	count int
	pix   [1024 * 4]byte
}
type clearBar struct {
	count uint8
	valid bool
	pix   [52 * 3]byte
}

// ClearCodec storage is independent of GFX's SurfaceToCache bitmap cache.
// Its protocol-defined fixed capacities are allocated only on first use.
// Cache reset resets the two cursors, not valid glyphs or cached V-bars.
type clearDecoder struct {
	seq            byte
	glyphs         []clearGlyph
	bars, short    []clearBar
	barAt, shortAt int
	pixels         []byte
	nsc            nscDecoder
}

func (d *clearDecoder) decode(dst *gfxBitmap, r image.Rectangle, data []byte) error {
	if !dst.contains(r) || len(data) < 2 || data[0]&^byte(7) != 0 || data[1] != d.seq {
		return errClear
	}
	flags := data[0]
	data = data[2:]
	if flags&2 != 0 && flags&1 == 0 {
		return errClear
	}
	index := -1
	if flags&1 != 0 {
		if len(data) < 2 || r.Dx()*r.Dy() > 1024 {
			return errClear
		}
		index = int(binary.LittleEndian.Uint16(data))
		data = data[2:]
		if index >= 4000 {
			return errClear
		}
	}
	if flags&4 != 0 {
		d.barAt, d.shortAt = 0, 0
	}
	if flags&2 != 0 {
		if len(data) != 0 || len(d.glyphs) == 0 || d.glyphs[index].count != r.Dx()*r.Dy() {
			return errClear
		}
		src := gfxBitmap{w: r.Dx(), h: r.Dy(), pix: d.glyphs[index].pix[:r.Dx()*r.Dy()*4]}
		if err := dst.copyFrom(&src, src.bounds(), r.Min); err != nil {
			return err
		}
		d.seq++
		return nil
	}
	if len(data) < 12 {
		return errClear
	}
	le := binary.LittleEndian
	n1, n2, n3 := uint64(le.Uint32(data)), uint64(le.Uint32(data[4:])), uint64(le.Uint32(data[8:]))
	data = data[12:]
	if n1+n2+n3 != uint64(len(data)) {
		return errClear
	}
	n := r.Dx() * r.Dy() * 4
	if cap(d.pixels) < n {
		d.pixels = make([]byte, n)
	} else {
		d.pixels = d.pixels[:n]
		clear(d.pixels)
	}
	b := gfxBitmap{w: r.Dx(), h: r.Dy(), pix: d.pixels}
	if err := clearResidual(&b, data[:int(n1)]); err != nil {
		return err
	}
	data = data[int(n1):]
	if err := d.decodeBands(&b, data[:int(n2)]); err != nil {
		return err
	}
	data = data[int(n2):]
	if err := d.decodeSubcodecs(&b, data); err != nil {
		return err
	}
	if index >= 0 {
		if d.glyphs == nil {
			d.glyphs = make([]clearGlyph, 4000)
		}
		e := &d.glyphs[index]
		e.count = n / 4
		copy(e.pix[:], b.pix)
	}
	if err := dst.copyFrom(&b, b.bounds(), r.Min); err != nil {
		return err
	}
	d.seq++
	return nil
}

func clearResidual(dst *gfxBitmap, data []byte) error {
	at := 0
	for len(data) > 0 {
		if len(data) < 4 {
			return errClear
		}
		blue, green, red := data[0], data[1], data[2]
		_, n, rest, err := alphaRun(data[2:])
		if err != nil || n == 0 || n > uint64((len(dst.pix)-at)/4) {
			return errClear
		}
		for range int(n) {
			dst.pix[at], dst.pix[at+1], dst.pix[at+2], dst.pix[at+3] = blue, green, red, 255
			at += 4
		}
		data = rest
	}
	return nil
}

func (d *clearDecoder) decodeBands(dst *gfxBitmap, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if d.bars == nil {
		d.bars = make([]clearBar, 32768)
		d.short = make([]clearBar, 16384)
	}
	le := binary.LittleEndian
	for len(data) > 0 {
		if len(data) < 11 {
			return errClear
		}
		x0, x1, y0, y1 := int(le.Uint16(data)), int(le.Uint16(data[2:])), int(le.Uint16(data[4:])), int(le.Uint16(data[6:]))
		blue, green, red := data[8], data[9], data[10]
		data = data[11:]
		if x0 > x1 || y0 > y1 || x1 >= dst.w || y1 >= dst.h || y1-y0 >= 52 {
			return errClear
		}
		h := y1 - y0 + 1
		for x := x0; x <= x1; x++ {
			if len(data) < 2 {
				return errClear
			}
			header := le.Uint16(data)
			data = data[2:]
			var bar *clearBar
			if header&0x8000 != 0 {
				bar = &d.bars[header&0x7fff]
				if !bar.valid || int(bar.count) != h {
					return errClear
				}
			} else {
				var short *clearBar
				var on int
				if header&0x4000 != 0 {
					if len(data) < 1 {
						return errClear
					}
					on = int(data[0])
					data = data[1:]
					short = &d.short[header&0x3fff]
					if !short.valid || on+int(short.count) > h {
						return errClear
					}
				} else {
					on = int(header & 255)
					off := int(header >> 8)
					if off < on || off > h || (off-on)*3 > len(data) {
						return errClear
					}
					short = &d.short[d.shortAt]
					d.shortAt = (d.shortAt + 1) % len(d.short)
					short.count, short.valid = uint8(off-on), true
					copy(short.pix[:], data[:(off-on)*3])
					data = data[(off-on)*3:]
				}
				bar = &d.bars[d.barAt]
				d.barAt = (d.barAt + 1) % len(d.bars)
				bar.count, bar.valid = uint8(h), true
				for y := 0; y < h; y++ {
					at := y * 3
					if y >= on && y < on+int(short.count) {
						copy(bar.pix[at:at+3], short.pix[(y-on)*3:][:3])
					} else {
						bar.pix[at], bar.pix[at+1], bar.pix[at+2] = blue, green, red
					}
				}
			}
			for y := 0; y < h; y++ {
				at := ((y0+y)*dst.w + x) * 4
				copy(dst.pix[at:at+3], bar.pix[y*3:][:3])
				dst.pix[at+3] = 255
			}
		}
	}
	return nil
}

func (d *clearDecoder) decodeSubcodecs(dst *gfxBitmap, data []byte) error {
	le := binary.LittleEndian
	for len(data) > 0 {
		if len(data) < 13 {
			return errClear
		}
		x, y, w, h := int(le.Uint16(data)), int(le.Uint16(data[2:])), int(le.Uint16(data[4:])), int(le.Uint16(data[6:]))
		n, codec := uint64(le.Uint32(data[8:])), data[12]
		data = data[13:]
		r := image.Rect(x, y, x+w, y+h)
		if !dst.contains(r) || n > uint64(len(data)) || n > uint64(w)*uint64(h)*3 {
			return errClear
		}
		payload := data[:int(n)]
		switch codec {
		case 0:
			if n != uint64(w)*uint64(h)*3 {
				return errClear
			}
			for yy := r.Min.Y; yy < r.Max.Y; yy++ {
				for xx := r.Min.X; xx < r.Max.X; xx++ {
					at := (yy*dst.w + xx) * 4
					copy(dst.pix[at:at+3], payload[:3])
					dst.pix[at+3] = 255
					payload = payload[3:]
				}
			}
		case 1:
			if err := d.nsc.decode(dst, r, payload, false); err != nil {
				return err
			}
		case 2:
			if err := clearRLEX(dst, r, payload); err != nil {
				return err
			}
		default:
			return errClear
		}
		data = data[int(n):]
	}
	return nil
}

func clearRLEX(dst *gfxBitmap, r image.Rectangle, data []byte) error {
	if len(data) < 1 || data[0] == 0 || data[0] > 127 {
		return errClear
	}
	count := int(data[0])
	data = data[1:]
	if len(data) < count*3 {
		return errClear
	}
	palette, data := data[:count*3], data[count*3:]
	indexBits := bits.Len(uint(count - 1))
	mask := byte(1<<indexBits - 1)
	at, total := 0, r.Dx()*r.Dy()
	for len(data) > 0 {
		code, run, rest, err := alphaRun(data)
		if err != nil {
			return errClear
		}
		stop, depth := int(code&mask), int(code>>indexBits)
		start := stop - depth
		if start < 0 || stop >= count || run > uint64(total-at) || depth+1 > total-at-int(run) {
			return errClear
		}
		for i := 0; i < int(run)+depth+1; i++ {
			index := start
			if i >= int(run) {
				index += i - int(run)
			}
			pos := ((r.Min.Y+at/r.Dx())*dst.w + r.Min.X + at%r.Dx()) * 4
			copy(dst.pix[pos:pos+3], palette[index*3:][:3])
			dst.pix[pos+3] = 255
			at++
		}
		data = rest
	}
	if at != total {
		return errClear
	}
	return nil
}
