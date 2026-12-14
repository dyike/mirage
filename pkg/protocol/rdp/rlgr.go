package rdp

import "math/bits"

var errRemoteFX = &ProtocolError{"invalid RemoteFX bitmap stream"}

func rfxParam(p *int, change int) int { *p = min(80, max(0, *p+change)); return *p >> 3 }

func rfxGR(r *zgBits, krp *int) uint32 {
	kr := *krp >> 3
	ones := uint32(0)
	for r.take(1) != 0 && !r.bad {
		ones++
		// RLGR3 encodes the sum of two signed 16-bit coefficients.
		if ones > 131070>>kr {
			r.bad = true
			return 0
		}
	}
	value := ones<<kr | r.take(kr)
	if ones == 0 {
		rfxParam(krp, -2)
	} else if ones != 1 {
		rfxParam(krp, int(ones))
	}
	return value
}

func rfxSigned(n uint32) int32 {
	if n&1 != 0 {
		return -int32((n + 1) >> 1)
	}
	return int32(n >> 1)
}

// decodeRLGR follows MS-RDPRFX 3.1.8.1.7.3, with bounded reads and signed
// 16-bit coefficient checks. Output size, not a sentinel, ends the stream;
// an encoder may append padding after the last coefficient.
func decodeRLGR(dst []int32, data []byte, mode byte) error {
	if (mode != 1 && mode != 4) || len(data) == 0 {
		return errRemoteFX
	}
	r := zgBits{data: data, limit: len(data) * 8}
	kp, krp, k := 8, 8, 1
	at := 0
	for at < len(dst) {
		if k != 0 {
			for r.take(1) == 0 && !r.bad {
				n := 1 << k
				if n > len(dst)-at {
					return errRemoteFX
				}
				clear(dst[at : at+n])
				at += n
				k = rfxParam(&kp, 4)
				if at == len(dst) {
					return nil
				}
			}
			if r.bad {
				return errRemoteFX
			}
			n := int(r.take(k))
			if r.bad || n > len(dst)-at {
				return errRemoteFX
			}
			clear(dst[at : at+n])
			at += n
			if at == len(dst) {
				return nil
			}
			sign := r.take(1)
			mag := rfxGR(&r, &krp) + 1
			if r.bad || mag > 32767+sign {
				return errRemoteFX
			}
			v := int32(mag)
			if sign != 0 {
				v = -v
			}
			dst[at] = v
			at++
			k = rfxParam(&kp, -6)
		} else {
			n := rfxGR(&r, &krp)
			if r.bad {
				return errRemoteFX
			}
			if mode == 1 {
				if n > 65535 {
					return errRemoteFX
				}
				dst[at] = rfxSigned(n)
				at++
				if n == 0 {
					k = rfxParam(&kp, 3)
				} else {
					k = rfxParam(&kp, -3)
				}
			} else {
				if n > 131070 {
					return errRemoteFX
				}
				a := r.take(bits.Len32(n))
				if r.bad || a > n || a > 65535 || n-a > 65535 {
					return errRemoteFX
				}
				b := n - a
				if a != 0 && b != 0 {
					k = rfxParam(&kp, -6)
				} else if a == 0 && b == 0 {
					k = rfxParam(&kp, 6)
				}
				dst[at] = rfxSigned(a)
				at++
				if at < len(dst) {
					dst[at] = rfxSigned(b)
					at++
				}
			}
		}
	}
	return nil
}
