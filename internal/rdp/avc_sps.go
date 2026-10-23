package rdp

// h264Bits reads RBSP directly from an escaped NAL, without allocating an
// unescaped copy. This is a size guard, not a replacement H.264 validator.
type h264Bits struct {
	data            []byte
	at, left, zeros int
	current         byte
	bad             bool
}

func (b *h264Bits) read(n int) uint32 {
	var v uint32
	for range n {
		if b.left == 0 {
			if b.at >= len(b.data) {
				b.bad = true
				return 0
			}
			c := b.data[b.at]
			b.at++
			if b.zeros == 2 && c == 3 {
				if b.at >= len(b.data) || b.data[b.at] > 3 {
					b.bad = true
					return 0
				}
				c = b.data[b.at]
				b.at++
				b.zeros = 0
			}
			if c == 0 {
				b.zeros = min(b.zeros+1, 2)
			} else {
				b.zeros = 0
			}
			b.current, b.left = c, 8
		}
		b.left--
		v = v<<1 | uint32(b.current>>b.left&1)
	}
	return v
}

func (b *h264Bits) ue() uint32 {
	n := 0
	for b.read(1) == 0 && !b.bad {
		n++
		if n > 30 {
			b.bad = true
			return 0
		}
	}
	return (uint32(1) << n) - 1 + b.read(n)
}

func (b *h264Bits) se() int64 {
	u := int64(b.ue())
	if u&1 != 0 {
		return (u + 1) / 2
	}
	return -u / 2
}

// validateAVCSPS bounds coded dimensions before VideoToolbox can allocate
// native reference pictures. Syntax and crop units follow ITU-T H.264
// 7.3.2.1.1 / 7.4.2.1.1. Only 8-bit 4:2:0 is negotiated by RDPGFX 8.1.
// VUI and slice validity remain the platform decoder's responsibility.
func validateAVCSPS(nal []byte, w, h int) error {
	if len(nal) < 5 || nal[0]&31 != 7 || w <= 0 || h <= 0 {
		return errAVC
	}
	b := h264Bits{data: nal[1:]}
	profile := b.read(8)
	if b.read(8)&3 != 0 {
		return errAVC
	}
	b.read(8) // level_idc
	if b.ue() > 31 {
		return errAVC
	}
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		if b.ue() != 1 || b.ue() != 0 || b.ue() != 0 {
			return errAVC
		}
		b.read(1) // qpprime_y_zero_transform_bypass_flag
		if b.read(1) != 0 {
			for i := range 8 {
				if b.read(1) == 0 {
					continue
				}
				last, next := int64(8), int64(8)
				n := 16
				if i >= 6 {
					n = 64
				}
				for range n {
					if next != 0 {
						delta := b.se()
						if delta < -128 || delta > 127 {
							return errAVC
						}
						next = (last + delta + 256) % 256
					}
					if next != 0 {
						last = next
					}
				}
			}
		}
	case 66, 77, 88: // baseline, main, extended imply 8-bit 4:2:0
	default:
		return errAVC
	}
	if b.ue() > 12 {
		return errAVC
	} // log2_max_frame_num_minus4
	switch b.ue() {
	case 0:
		if b.ue() > 12 {
			return errAVC
		}
	case 1:
		b.read(1)
		b.se()
		b.se()
		n := b.ue()
		if n > 255 {
			return errAVC
		}
		for range n {
			b.se()
		}
	case 2:
	default:
		return errAVC
	}
	if b.ue() > 16 {
		return errAVC
	} // max_num_ref_frames
	b.read(1)
	wm, hm := uint64(b.ue())+1, uint64(b.ue())+1
	frameOnly := b.read(1)
	if frameOnly == 0 {
		b.read(1)
	}
	b.read(1)
	var l, r, t, bottom uint64
	if b.read(1) != 0 {
		l, r, t, bottom = uint64(b.ue()), uint64(b.ue()), uint64(b.ue()), uint64(b.ue())
	}
	codedW, codedH := wm*16, hm*16*uint64(2-frameOnly)
	cropW, cropH := (l+r)*2, (t+bottom)*2*uint64(2-frameOnly)
	if b.bad || codedW > uint64((w+15)&^15) || codedH > uint64((h+31)&^31) || cropW >= codedW || cropH >= codedH {
		return errAVC
	}
	displayW, displayH := codedW-cropW, codedH-cropH
	if displayW < uint64(w) || displayH < uint64(h) || displayW > uint64((w+15)&^15) || displayH > uint64((h+15)&^15) {
		return errAVC
	}
	return nil
}
