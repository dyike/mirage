package rdp

var errProgressive = &ProtocolError{"invalid RemoteFX Progressive bitmap or tile state"}

// srlDecoder only advances for coefficients whose prior sign is zero.
// Zero runs persist across bands, skipped bands and intervening raw values.
// An escaping zero run can supply the last coefficient without consuming a
// following unary value; the encoder's final zero byte is padding.
type srlDecoder struct {
	bits         zgBits
	kp, k, zeros int
	nonzero      bool
}

func newSRL(data []byte) srlDecoder {
	return srlDecoder{bits: zgBits{data: data, limit: len(data) * 8}, kp: 8, k: 1}
}

func (d *srlDecoder) next(nBits int) (int32, error) {
	if nBits < 1 || nBits > 23 {
		return 0, errProgressive
	}
	if d.zeros > 0 {
		d.zeros--
		return 0, nil
	}
	if !d.nonzero {
		if d.bits.take(1) == 0 {
			if d.bits.bad {
				return 0, errProgressive
			}
			d.zeros = (1 << d.k) - 1
			d.k = rfxParam(&d.kp, 4)
			return 0, nil
		}
		d.zeros = int(d.bits.take(d.k))
		d.k = rfxParam(&d.kp, -6)
		d.nonzero = true
		if d.bits.bad {
			return 0, errProgressive
		}
		if d.zeros > 0 {
			d.zeros--
			return 0, nil
		}
	}
	sign := d.bits.take(1)
	mag, maxMag := int32(1), int32(1<<nBits)-1
	for mag < maxMag && d.bits.take(1) == 0 && !d.bits.bad {
		mag++
	}
	if d.bits.bad {
		return 0, errProgressive
	}
	d.nonzero = false
	if sign != 0 {
		mag = -mag
	}
	return mag, nil
}

// The reduced DWT has odd low-frequency lengths. Mirror the final high
// sample; at the outer 64-pixel level, the omitted 32nd high sample is zero.
func progressiveEven(low, high []int32, ss, n, highCount, i int) int32 {
	prev, cur := max(0, i-1), min(i, n-2)
	a, b := int32(0), int32(0)
	if prev < highCount {
		a = high[prev*ss]
	}
	if cur < highCount {
		b = high[cur*ss]
	}
	return low[i*ss] - ((a + b + 1) >> 1)
}

func progressiveLine(dst []int32, ds int, low, high []int32, ss, n, highCount, out int) {
	// Each even sample feeds two odd ones: compute the evens once.
	var even [33]int32
	evens := out/2 + 1
	// Interior samples have both neighbours in range (prev=i-1, cur=i).
	interior := min(evens, highCount, n-1)
	even[0] = progressiveEven(low, high, ss, n, highCount, 0)
	for i := 1; i < interior; i++ {
		even[i] = low[i*ss] - ((high[(i-1)*ss] + high[i*ss] + 1) >> 1)
	}
	for i := max(1, interior); i < evens; i++ {
		even[i] = progressiveEven(low, high, ss, n, highCount, i)
	}
	for i := 0; 2*i < out; i++ {
		dst[2*i*ds] = even[i]
		if 2*i+1 < out {
			h := int32(0)
			if i < highCount {
				h = high[i*ss]
			}
			dst[(2*i+1)*ds] = 2*h + ((even[i] + even[i+1]) >> 1)
		}
	}
}

// progressiveInverseDWT uses the reduce/extrapolate band sizes from
// MS-RDPEGFX 3.2.8.1.2.2. The final synthetic row/column are never stored.
func progressiveInverseDWT(coeff, scratch []int32) {
	for _, level := range [...]struct{ at, n, high, out int }{{3807, 9, 8, 17}, {3007, 17, 16, 33}, {0, 33, 31, 64}} {
		n, h, out, at := level.n, level.high, level.out, level.at
		hl, lh, hh, ll := coeff[at:at+n*h], coeff[at+n*h:at+2*n*h], coeff[at+2*n*h:at+2*n*h+h*h], coeff[at+2*n*h+h*h:at+2*n*h+h*h+n*n]
		for y := 0; y < n; y++ {
			progressiveLine(scratch[y*out:], 1, ll[y*n:], hl[y*h:], 1, n, h, out)
		}
		for y := 0; y < h; y++ {
			progressiveLine(scratch[n*out+y*out:], 1, lh[y*n:], hh[y*h:], 1, n, h, out)
		}
		for x := 0; x < out; x++ {
			progressiveLine(coeff[at+x:], out, scratch[x:], scratch[n*out+x:], out, n, h, out)
		}
	}
}

type progressiveBand struct{ at, count, q int }

var progressiveBands = [2][10]progressiveBand{
	{{0, 1024, 7}, {1024, 1024, 8}, {2048, 1024, 9}, {3072, 256, 4}, {3328, 256, 5}, {3584, 256, 6}, {3840, 64, 1}, {3904, 64, 2}, {3968, 64, 3}, {4032, 64, 0}},
	{{0, 1023, 7}, {1023, 1023, 8}, {2046, 961, 9}, {3007, 272, 4}, {3279, 272, 5}, {3551, 256, 6}, {3807, 72, 1}, {3879, 72, 2}, {3951, 64, 3}, {4015, 81, 0}},
}

func progressiveScale(v int32, position byte) (int32, error) {
	if position > 23 {
		return 0, errProgressive
	}
	n := int64(v)
	if position == 0 {
		n >>= 1
	} else {
		n <<= position - 1
	}
	if n < -(1<<24) || n > 1<<24 {
		return 0, errProgressive
	}
	return int32(n), nil
}

// firstProgressiveComponent reconstructs fixed-point DWT reference data,
// independently of the later inverse transform. Sign records this pass's
// coefficient sign, rather than the sign of an older difference reference.
func firstProgressiveComponent(current []int32, sign []int8, decoded []int32, positions [10]byte, reduced, difference bool) error {
	layout := 0
	if reduced {
		layout = 1
	}
	bands := &progressiveBands[layout]
	ll := bands[9].at
	for i := ll + 1; i < 4096; i++ {
		decoded[i] += decoded[i-1]
		if decoded[i] < -32768 || decoded[i] > 32767 {
			return errProgressive
		}
	}
	for band, span := range bands {
		if positions[band] > 23 {
			return errProgressive
		}
		for i := span.at; i < span.at+span.count; i++ {
			v, err := progressiveScale(decoded[i], positions[band])
			if err != nil {
				return err
			}
			if difference {
				v += current[i]
			}
			if v < -(1<<24) || v > 1<<24 {
				return errProgressive
			}
			current[i] = v
			sign[i] = 0
			if band != 9 {
				if decoded[i] < 0 {
					sign[i] = -1
				} else if decoded[i] > 0 {
					sign[i] = 1
				}
			}
		}
	}
	return nil
}

func upgradeProgressiveComponent(current []int32, sign []int8, before, after [10]byte, reduced bool, srlData, rawData []byte) error {
	layout := 0
	if reduced {
		layout = 1
	}
	srl := newSRL(srlData)
	raw := zgBits{data: rawData, limit: len(rawData) * 8}
	for band, span := range progressiveBands[layout] {
		if after[band] > before[band] || before[band] > 23 {
			return errProgressive
		}
		nBits := int(before[band] - after[band])
		if nBits == 0 {
			continue
		}
		for i := span.at; i < span.at+span.count; i++ {
			var input int32
			if band == 9 || sign[i] != 0 {
				input = int32(raw.take(nBits))
				if raw.bad {
					return errProgressive
				}
				if band != 9 && sign[i] < 0 {
					input = -input
				}
			} else {
				var err error
				input, err = srl.next(nBits)
				if err != nil {
					return err
				}
				if input < 0 {
					sign[i] = -1
				} else if input > 0 {
					sign[i] = 1
				}
			}
			v, err := progressiveScale(input, after[band])
			if err != nil {
				return err
			}
			v += current[i]
			if v < -(1<<24) || v > 1<<24 {
				return errProgressive
			}
			current[i] = v
		}
	}
	// Both substreams are byte-padded. SRL additionally has one zero byte
	// and can end after an escaping zero run, before its final run-length
	// terminator (up to eleven bits) is consumed. Bound all three together.
	if raw.limit-raw.bit > 7 || srl.bits.limit-srl.bits.bit > 31 {
		return errProgressive
	}
	return nil
}
