package rdp

import (
	"encoding/binary"
	"image"
)

var errNSC = &ProtocolError{"invalid NSCodec bitmap stream"}

type nscDecoder struct{ planes []byte }

// nscPlane implements MS-RDPNSC 3.1.8.1: repeated byte pairs introduce
// short/long runs; the final four bytes are always literal, even when equal.
func nscPlane(dst, src []byte) error {
	if len(src) == len(dst) {
		copy(dst, src)
		return nil
	}
	if len(src) < 4 || len(src) > len(dst) || len(dst) <= 4 {
		return errNSC
	}
	tail := src[len(src)-4:]
	src = src[:len(src)-4]
	at, end := 0, len(dst)-4
	for len(src) > 0 {
		value, n := src[0], uint64(1)
		if len(src) >= 2 && src[1] == value {
			if len(src) < 3 {
				return errNSC
			}
			n = uint64(src[2]) + 2
			if src[2] == 255 {
				if len(src) < 7 {
					return errNSC
				}
				n = uint64(binary.LittleEndian.Uint32(src[3:]))
				src = src[7:]
			} else {
				src = src[3:]
			}
		} else {
			src = src[1:]
		}
		if n == 0 || n > uint64(end-at) {
			return errNSC
		}
		for range int(n) {
			dst[at] = value
			at++
		}
	}
	if at != end {
		return errNSC
	}
	copy(dst[at:], tail)
	return nil
}

func (d *nscDecoder) decode(dst *gfxBitmap, r image.Rectangle, data []byte, bottomUp bool) error {
	if !dst.contains(r) || len(data) < 20 || data[16] < 1 || data[16] > 7 || data[17] > 1 {
		return errNSC
	}
	cll, subsample := data[16], data[17] != 0
	w, h := r.Dx(), r.Dy()
	yw, cw, ch := w, w, h
	if subsample {
		yw = (w + 7) &^ 7
		cw, ch = yw/2, (h+1)/2
	}
	sizes := [4]int{yw * h, cw * ch, cw * ch, w * h}
	var counts [4]int
	total, storage := uint64(0), 0
	for i := range 4 {
		n := uint64(binary.LittleEndian.Uint32(data[i*4:]))
		if n > uint64(sizes[i]) || n == 0 && i != 3 {
			return errNSC
		}
		counts[i] = int(n)
		total += n
		storage += sizes[i]
	}
	if total != uint64(len(data)-20) {
		return errNSC
	}
	if cap(d.planes) < storage {
		d.planes = make([]byte, storage)
	} else {
		d.planes = d.planes[:storage]
	}
	data = data[20:]
	var planes [4][]byte
	at := 0
	for i := range 4 {
		planes[i] = d.planes[at : at+sizes[i]]
		at += sizes[i]
		if i == 3 && counts[i] == 0 {
			continue
		}
		if err := nscPlane(planes[i], data[:counts[i]]); err != nil {
			return err
		}
		data = data[counts[i]:]
	}
	for y := 0; y < h; y++ {
		sy := y
		if bottomUp {
			sy = h - 1 - y
		}
		row := dst.pix[((r.Min.Y+y)*dst.w+r.Min.X)*4:][:w*4]
		for x := 0; x < w; x++ {
			ci := sy*cw + x
			if subsample {
				ci = sy/2*cw + x/2
			}
			yy := int(planes[0][sy*yw+x])
			co, cg := int(int8(planes[1][ci]<<(cll-1))), int(int8(planes[2][ci]<<(cll-1)))
			alpha := byte(255)
			if dst.alpha && counts[3] != 0 {
				alpha = planes[3][sy*w+x]
			}
			row[x*4], row[x*4+1], row[x*4+2], row[x*4+3] = clampByte(yy-co-cg), clampByte(yy+cg), clampByte(yy+co-cg), alpha
		}
	}
	return nil
}
