package rdp

// rfxDequant reconstructs LL3 deltas and scales ten bands into 11.5 fixed
// point. Fixed-point precision is local to the decoder, not a wire field.
// Band order is HL1,LH1,HH1,HL2,LH2,HH2,HL3,LH3,HH3,LL3.
func rfxDequant(coeff []int32, quant []byte) error {
	if len(coeff) != 4096 || len(quant) != 5 {
		return errRemoteFX
	}
	for i := 4033; i < 4096; i++ {
		coeff[i] += coeff[i-1]
		if coeff[i] < -32768 || coeff[i] > 32767 {
			return errRemoteFX
		}
	}
	at := 0
	for band, q := range [...]int{8, 7, 9, 5, 4, 6, 2, 1, 3, 0} {
		n := 1024
		if band >= 3 {
			n = 256
		}
		if band >= 6 {
			n = 64
		}
		factor := (quant[q/2] >> ((q & 1) * 4)) & 15
		if factor < 6 {
			return errRemoteFX
		}
		shift := factor - 6 + 5
		for i := at; i < at+n; i++ {
			v := int64(coeff[i]) << shift
			// Bound malformed coefficients before the six lifting passes.
			// Valid pixel transforms are far below this arithmetic guard.
			if v < -(1<<24) || v > 1<<24 {
				return errRemoteFX
			}
			coeff[i] = int32(v)
		}
		at += n
	}
	return nil
}

// inverse53 follows the two equations in MS-RDPRFX 3.1.8.2.4, including
// doubled high-frequency coefficients and mirrored endpoint samples.
func inverse53(dst []int32, ds int, low, high []int32, ss, n int) {
	for i := 0; i < n; i++ {
		dst[2*i*ds] = low[i*ss] - ((high[max(0, i-1)*ss] + high[i*ss] + 1) >> 1)
	}
	for i := 0; i < n; i++ {
		dst[(2*i+1)*ds] = 2*high[i*ss] + ((dst[2*i*ds] + dst[2*min(i+1, n-1)*ds]) >> 1)
	}
}

func rfxInverseDWT(coeff, scratch []int32) {
	for _, level := range [...]struct{ at, n int }{{3840, 8}, {3072, 16}, {0, 32}} {
		n, at := level.n, level.at
		size := n * n
		hl, lh, hh, ll := coeff[at:at+size], coeff[at+size:at+2*size], coeff[at+2*size:at+3*size], coeff[at+3*size:at+4*size]
		for y := 0; y < n; y++ {
			inverse53(scratch[y*2*n:], 1, ll[y*n:], hl[y*n:], 1, n)
			inverse53(scratch[2*size+y*2*n:], 1, lh[y*n:], hh[y*n:], 1, n)
		}
		for x := 0; x < 2*n; x++ {
			inverse53(coeff[at+x:], 2*n, scratch[x:], scratch[2*size+x:], 2*n, n)
		}
	}
}

func rfxColor(dst []byte, y, cb, cr int32) {
	// Scale the normative conversion matrix by 1,000,000. Wide intermediates
	// avoid overflow on malformed but arithmetically bounded coefficients.
	yy := int64(y+128*32) * 1000000
	cbb, crr := int64(cb), int64(cr)
	const scale = 32 * 1000000
	dst[0] = clampByte(int((yy + 1769905*cbb + 13*crr) / scale))
	dst[1] = clampByte(int((yy - 343730*cbb - 714401*crr) / scale))
	dst[2] = clampByte(int((yy + 1402525*crr) / scale))
	dst[3] = 255
}
