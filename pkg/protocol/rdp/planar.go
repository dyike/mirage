package rdp

import "image"

var errPlanar = &ProtocolError{"invalid RDP Planar bitmap stream"}

type planarDecoder struct{ planes []byte }

func planarDelta(v byte) byte {
	d := v >> 1
	if v&1 != 0 {
		return ^d
	}
	return d
}

// planarPlane decodes MS-RDPEGDI 3.1.9.2 scanline RLE. Each row resets its
// initial delta to zero; subsegments within a row retain the last RAW value.
// The first row contains absolute bytes, subsequent rows contain deltas.
func planarPlane(dst, data []byte, w, h int) ([]byte, error) {
	for y := 0; y < h; y++ {
		row := dst[y*w : (y+1)*w]
		last := byte(0)
		for x := 0; x < w; {
			if len(data) == 0 {
				return nil, errPlanar
			}
			control := data[0]
			data = data[1:]
			if control == 0 {
				return nil, errPlanar
			}
			raw, run := int(control>>4), int(control&15)
			if run == 1 {
				run, raw = 16+raw, 0
			} else if run == 2 {
				run, raw = 32+raw, 0
			}
			if raw > len(data) || raw+run > w-x {
				return nil, errPlanar
			}
			for i := 0; i < raw; i++ {
				last = data[i]
				if y == 0 {
					row[x] = last
				} else {
					last = planarDelta(last)
					row[x] = dst[(y-1)*w+x] + last
				}
				x++
			}
			data = data[raw:]
			if y == 0 {
				for range run {
					row[x] = last
					x++
				}
			} else {
				for range run {
					row[x] = dst[(y-1)*w+x] + last
					x++
				}
			}
		}
	}
	return data, nil
}

func clampByte(n int) byte {
	if n < 0 {
		return 0
	}
	if n > 255 {
		return 255
	}
	return byte(n)
}

// decode writes BGRA after all planes and trailing lengths have validated.
// bottomUp is for legacy bitmap updates, not GFX's top-down wire surfaces.
// swapYCoCgRB compensates the specified 24-bpp server conversion bug; the
// caller knows the original bitmap depth (NA alone cannot determine it).
func (d *planarDecoder) decode(dst *gfxBitmap, r image.Rectangle, data []byte, bottomUp, swapYCoCgRB bool) error {
	if !dst.contains(r) || len(data) == 0 {
		return errPlanar
	}
	header := data[0]
	data = data[1:]
	cll := header & 7
	subsampled, rle, noAlpha := header&8 != 0, header&16 != 0, header&32 != 0
	if subsampled && cll == 0 {
		return errPlanar
	}
	w, h := r.Dx(), r.Dy()
	n := w * h
	cw, ch := w, h
	if subsampled {
		cw, ch = (w+1)/2, (h+1)/2
	}
	var planes [4][]byte
	if rle {
		if cap(d.planes) < 4*n {
			d.planes = make([]byte, 4*n)
		} else {
			d.planes = d.planes[:4*n]
		}
	}
	for i := 0; i < 4; i++ {
		if i == 0 && noAlpha {
			continue
		}
		pw, ph := w, h
		if i >= 2 {
			pw, ph = cw, ch
		}
		if rle {
			planes[i] = d.planes[i*n : i*n+pw*ph]
			var err error
			data, err = planarPlane(planes[i], data, pw, ph)
			if err != nil {
				return err
			}
		} else {
			if len(data) < pw*ph {
				return errPlanar
			}
			planes[i], data = data[:pw*ph], data[pw*ph:]
		}
	}
	// The optional one-byte pad exists only in non-RLE streams. Reserved
	// format-header bits and the pad's value do not change plane contents.
	if rle && len(data) != 0 || !rle && len(data) > 1 {
		return errPlanar
	}
	for y := 0; y < h; y++ {
		sy := y
		if bottomUp {
			sy = h - 1 - y
		}
		out := dst.pix[((r.Min.Y+y)*dst.w+r.Min.X)*4:][:w*4]
		for x := 0; x < w; x++ {
			i := sy*w + x
			red, green, blue := planes[1][i], byte(0), byte(0)
			if cll == 0 {
				green, blue = planes[2][i], planes[3][i]
			} else {
				ci := i
				if subsampled {
					ci = sy/2*cw + x/2
				}
				// Co/Cg are reduced signed 9-bit values. Restore their half
				// values with the sign bit in bit 7, before inverse YCoCg.
				co, cg := int(int8(planes[2][ci]<<(cll-1))), int(int8(planes[3][ci]<<(cll-1)))
				yy := int(red)
				red, green, blue = clampByte(yy+co-cg), clampByte(yy+cg), clampByte(yy-co-cg)
				if swapYCoCgRB {
					red, blue = blue, red
				}
			}
			alpha := byte(255)
			if !noAlpha && dst.alpha {
				alpha = planes[0][i]
			}
			out[x*4], out[x*4+1], out[x*4+2], out[x*4+3] = blue, green, red, alpha
		}
	}
	return nil
}
