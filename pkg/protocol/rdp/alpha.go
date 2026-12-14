package rdp

import (
	"encoding/binary"
	"image"
)

var errAlpha = &ProtocolError{"invalid graphics Alpha bitmap stream"}

// alphaRun reads one MS-RDPEGFX 2.2.4.3.1 segment. A zero run consumes its
// encoded bytes and is harmless; all runs together must cover the image.
func alphaRun(data []byte) (value byte, count uint64, rest []byte, err error) {
	if len(data) < 2 {
		return 0, 0, nil, errAlpha
	}
	value, count, rest = data[0], uint64(data[1]), data[2:]
	if count == 255 {
		if len(rest) < 2 {
			return 0, 0, nil, errAlpha
		}
		count, rest = uint64(binary.LittleEndian.Uint16(rest)), rest[2:]
		if count == 65535 {
			if len(rest) < 4 {
				return 0, 0, nil, errAlpha
			}
			count, rest = uint64(binary.LittleEndian.Uint32(rest)), rest[4:]
		}
	}
	return
}

func decodeAlpha(dst *gfxBitmap, r image.Rectangle, data []byte) error {
	if !dst.contains(r) || len(data) < 4 || binary.LittleEndian.Uint16(data) != 0x414c {
		return errAlpha
	}
	rle := binary.LittleEndian.Uint16(data[2:]) != 0
	data = data[4:]
	pixels := uint64(r.Dx()) * uint64(r.Dy())
	if !rle {
		if uint64(len(data)) != pixels {
			return errAlpha
		}
	} else {
		// Validate before touching a surface. No scratch buffer or per-run
		// descriptors are needed, even for a fully uncompressible image.
		n := pixels
		for rest := data; len(rest) > 0; {
			_, run, tail, err := alphaRun(rest)
			if err != nil || run > n {
				return errAlpha
			}
			n -= run
			rest = tail
		}
		if n != 0 {
			return errAlpha
		}
	}
	var value byte
	var left uint64
	for y := r.Min.Y; y < r.Max.Y; y++ {
		row := dst.pix[(y*dst.w+r.Min.X)*4:][:r.Dx()*4]
		for x := 3; x < len(row); x += 4 {
			if !rle {
				value, data = data[0], data[1:]
			} else {
				for left == 0 {
					value, left, data, _ = alphaRun(data)
				}
				left--
			}
			if dst.alpha {
				row[x] = value
			} else {
				row[x] = 255
			}
		}
	}
	return nil
}
