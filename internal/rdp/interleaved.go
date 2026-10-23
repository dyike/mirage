package rdp

// decodeInterleaved decodes MS-RDPBCGR 3.1.9 into tightly packed bottom-up
// pixels. Previous-row operations act on encoded pixel values, before
// palette expansion or 15/16-bit color conversion. Callers own scratch.
func decodeInterleaved(data, dst []byte, w, h, depth int) error {
	if w <= 0 || h <= 0 || (depth != 8 && depth != 15 && depth != 16 && depth != 24) {
		return errBitmap
	}
	bpp := (depth + 7) / 8
	if uint64(w)*uint64(h)*uint64(bpp) != uint64(len(dst)) {
		return errBitmap
	}
	r := wireReader{b: data}
	white := uint32(1)<<uint(depth) - 1
	fg := white
	pos, total := 0, w*h
	first, insert := true, false
	readPixel := func() uint32 {
		var v uint32
		for i := range bpp {
			v |= uint32(r.u8()) << uint(i*8)
		}
		return v
	}
	writePixel := func(v uint32) {
		for i := range bpp {
			dst[pos*bpp+i] = byte(v >> uint(i*8))
		}
		pos++
	}
	previous := func() uint32 {
		if first {
			return 0
		}
		var v uint32
		for i := range bpp {
			v |= uint32(dst[(pos-w)*bpp+i]) << uint(i*8)
		}
		return v
	}
	for len(r.b) > 0 && r.err == nil {
		if first && pos >= w {
			first, insert = false, false
		}
		header := r.u8()
		code, n := int(header>>5), int(header&31)
		if header >= 0xc0 {
			code, n = int(header>>4), int(header&15)
		}
		if header >= 0xf0 {
			code = int(header)
			n = 0
		}
		special := code == 0xf9 || code == 0xfa || code == 0xfd || code == 0xfe
		if !special {
			switch {
			case code >= 0xf0:
				n = int(r.u8())
				n |= int(r.u8()) << 8
			case code == 2 || code == 13:
				if n == 0 {
					n = int(r.u8()) + 1
				} else {
					n *= 8
				}
			case n == 0:
				if code < 12 {
					n = int(r.u8()) + 32
				} else {
					n = int(r.u8()) + 16
				}
			}
		}
		switch code {
		case 0xf0, 0xf1, 0xf2, 0xf3, 0xf4:
			code -= 0xf0
		case 0xf6:
			code = 12
		case 0xf7:
			code = 13
		case 0xf8:
			code = 14
		}
		if special {
			n = 1
			if code == 0xf9 || code == 0xfa {
				n = 8
			}
		}
		pixels := n
		if code == 14 {
			pixels *= 2
		}
		if r.err != nil || n <= 0 || pixels > total-pos {
			return errBitmap
		}
		if code == 0 {
			for i := range n {
				v := previous()
				if i == 0 && insert {
					v ^= fg
				}
				writePixel(v)
			}
			insert = true
			continue
		}
		insert = false
		switch code {
		case 1, 12:
			if code == 12 {
				fg = readPixel()
			}
			for range n {
				writePixel(previous() ^ fg)
			}
		case 2, 13, 0xf9, 0xfa:
			if code == 13 {
				fg = readPixel()
			}
			var mask byte
			for i := range n {
				if i&7 == 0 {
					if code == 0xf9 {
						mask = 3
					} else if code == 0xfa {
						mask = 5
					} else {
						mask = r.u8()
					}
				}
				v := previous()
				if mask&1 != 0 {
					v ^= fg
				}
				mask >>= 1
				writePixel(v)
			}
		case 3:
			v := readPixel()
			for range n {
				writePixel(v)
			}
		case 4:
			for range n {
				writePixel(readPixel())
			}
		case 14:
			a, b := readPixel(), readPixel()
			for range n {
				writePixel(a)
				writePixel(b)
			}
		case 0xfd:
			writePixel(white)
		case 0xfe:
			writePixel(0)
		default:
			return errBitmap
		}
	}
	if r.err != nil || pos != total {
		return errBitmap
	}
	return nil
}
