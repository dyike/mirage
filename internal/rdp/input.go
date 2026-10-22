package rdp

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

var errInput = errors.New("rdp: unsupported or invalid input event")

// inputEvent is the common representation for fast and slow input. flags
// use the slow-path keyboard/pointer values; packet encoding translates
// keyboard flags to the compact fast-path representation.
type inputEvent struct{ kind, flags, a, b uint16 }

func scanCode(sym uint32) (scan uint16, extended bool) {
	if sym >= 'A' && sym <= 'Z' {
		sym += 'a' - 'A'
	}
	if sym >= 'a' && sym <= 'z' {
		return uint16([26]byte{0x1e, 0x30, 0x2e, 0x20, 0x12, 0x21, 0x22, 0x23, 0x17, 0x24, 0x25, 0x26, 0x32, 0x31, 0x18, 0x19, 0x10, 0x13, 0x1f, 0x14, 0x16, 0x2f, 0x11, 0x2d, 0x15, 0x2c}[sym-'a']), false
	}
	if sym >= '1' && sym <= '9' {
		return uint16(sym - '1' + 2), false
	}
	if sym >= 0xffbe && sym <= 0xffc7 {
		return uint16(sym - 0xffbe + 0x3b), false
	}
	if sym >= 0xffb0 && sym <= 0xffb9 {
		return uint16([10]byte{0x52, 0x4f, 0x50, 0x51, 0x4b, 0x4c, 0x4d, 0x47, 0x48, 0x49}[sym-0xffb0]), false
	}
	switch sym {
	case '0', ')':
		return 0x0b, false
	case '!':
		return 0x02, false
	case '@':
		return 0x03, false
	case '#':
		return 0x04, false
	case '$':
		return 0x05, false
	case '%':
		return 0x06, false
	case '^':
		return 0x07, false
	case '&':
		return 0x08, false
	case '*':
		return 0x09, false
	case '(':
		return 0x0a, false
	case '-', '_':
		return 0x0c, false
	case '=', '+':
		return 0x0d, false
	case '[', '{':
		return 0x1a, false
	case ']', '}':
		return 0x1b, false
	case ';', ':':
		return 0x27, false
	case '\'', '"':
		return 0x28, false
	case '`', '~':
		return 0x29, false
	case '\\', '|':
		return 0x2b, false
	case ',', '<':
		return 0x33, false
	case '.', '>':
		return 0x34, false
	case '/', '?':
		return 0x35, false
	case ' ':
		return 0x39, false
	case 0xff08:
		return 0x0e, false
	case 0xff09, 0xfe20:
		return 0x0f, false
	case 0xff0d:
		return 0x1c, false
	case 0xff1b:
		return 0x01, false
	case 0xffff:
		return 0x53, true
	case 0xff50, 0xff95:
		return 0x47, sym == 0xff50
	case 0xff51, 0xff96:
		return 0x4b, sym == 0xff51
	case 0xff52, 0xff97:
		return 0x48, sym == 0xff52
	case 0xff53, 0xff98:
		return 0x4d, sym == 0xff53
	case 0xff54, 0xff99:
		return 0x50, sym == 0xff54
	case 0xff55, 0xff9a:
		return 0x49, sym == 0xff55
	case 0xff56, 0xff9b:
		return 0x51, sym == 0xff56
	case 0xff57, 0xff9c:
		return 0x4f, sym == 0xff57
	case 0xff63, 0xff9e:
		return 0x52, sym == 0xff63
	case 0xff9f:
		return 0x53, false
	case 0xff9d:
		return 0x4c, false
	case 0xff8d:
		return 0x1c, true
	case 0xffaa:
		return 0x37, false
	case 0xffab:
		return 0x4e, false
	case 0xffad:
		return 0x4a, false
	case 0xffae:
		return 0x53, false
	case 0xffaf:
		return 0x35, true
	case 0xffc8:
		return 0x57, false
	case 0xffc9:
		return 0x58, false
	case 0xffe1:
		return 0x2a, false
	case 0xffe2:
		return 0x36, false
	case 0xffe3:
		return 0x1d, false
	case 0xffe4:
		return 0x1d, true
	case 0xffe5:
		return 0x3a, false
	case 0xffe9:
		return 0x38, false
	case 0xffea, 0xfe03:
		return 0x38, true
	case 0xffe7, 0xffeb:
		return 0x5b, true
	case 0xffe8, 0xffec:
		return 0x5c, true
	case 0xff67:
		return 0x5d, true
	case 0xff7f:
		return 0x45, false
	case 0xff14:
		return 0x46, false
	case 0xff61:
		return 0x37, true
	}
	return 0, false
}

// shiftedASCII lists printable characters typed with Shift on a US
// layout; they share a scancode with their unshifted key.
const shiftedASCII = `~!@#$%^&*()_+{}|:"<>?`

// needsShift reports whether sym's scancode would type a different
// character unless Shift is held.
func needsShift(sym uint32) bool {
	return sym >= 'A' && sym <= 'Z' || sym < 0x80 && strings.ContainsRune(shiftedASCII, rune(sym))
}

// keyEvents converts a keysym. shifted reports whether a Shift key is down:
// without it, characters that need Shift are sent as Unicode so that a
// software keyboard's "A" or "(" is not typed as "a" or "9".
func keyEvents(dst []inputEvent, sym uint32, down, unicode, shifted bool) ([]inputEvent, error) {
	if unicode && !shifted && needsShift(sym) {
		sym |= 0x01000000 // the Unicode keysym of the same character
	}
	flags := uint16(0)
	if !down {
		flags = 0x8000
	}
	if sym == 0xff13 { // Pause has an E1 Ctrl / NumLock sequence, no separate release.
		if down {
			dst = append(dst, inputEvent{4, 0x200, 0x1d, 0}, inputEvent{4, 0, 0x45, 0}, inputEvent{4, 0x8200, 0x1d, 0}, inputEvent{4, 0x8000, 0x45, 0})
		}
		return dst, nil
	}
	if code, ext := scanCode(sym); code != 0 {
		if ext {
			flags |= 0x100
		}
		return append(dst, inputEvent{4, flags, code, 0}), nil
	}
	r := rune(sym)
	if sym&0xff000000 == 0x01000000 {
		r = rune(sym & 0xffffff)
	} else if sym < 0xa0 || sym > 0xff {
		return dst, errInput
	}
	if !unicode || !utf8.ValidRune(r) {
		return dst, errInput
	}
	if r <= 0xffff {
		return append(dst, inputEvent{5, flags, uint16(r), 0}), nil
	}
	a, b := utf16.EncodeRune(r)
	return append(dst, inputEvent{5, flags, uint16(a), 0}, inputEvent{5, flags, uint16(b), 0}), nil
}

func pointerEvents(dst []inputEvent, old, buttons uint8, x, y int, horizontal bool) ([]inputEvent, error) {
	if buttons&0x80 != 0 {
		return dst, errInput
	}
	x, y = max(0, min(x, 65535)), max(0, min(y, 65535))
	dst = append(dst, inputEvent{0x8001, 0x800, uint16(x), uint16(y)})
	for i, flag := range [3]uint16{0x1000, 0x4000, 0x2000} { // X11 mask order: left, middle, right
		bit := uint8(1 << i)
		if (old^buttons)&bit != 0 {
			if buttons&bit != 0 {
				flag |= 0x8000
			}
			dst = append(dst, inputEvent{0x8001, flag, uint16(x), uint16(y)})
		}
	}
	for i, flag := range [4]uint16{0x200 | 120, 0x200 | 0x188, 0x400 | 0x188, 0x400 | 120} {
		bit := uint8(8 << i)
		if buttons&^old&bit == 0 {
			continue
		}
		if i >= 2 && !horizontal {
			return dst[:0], errInput
		}
		dst = append(dst, inputEvent{0x8001, flag, uint16(x), uint16(y)})
	}
	return dst, nil
}

// wheelUnits converts a scroll of dx, dy remote pixels (positive: right,
// down) into whole vertical and horizontal wheel units (positive: up,
// right), keeping fractions in rest. Chrome and Edge scroll 100 CSS pixels
// per notch (120), so a pixel is 120/scale units and pages follow the
// finger; other apps scroll three lines per notch, a little less.
func wheelUnits(rest *[2]float64, dx, dy float64, scale uint32) [2]int {
	k := 120 / float64(max(100, scale))
	rest[0] -= dy * k
	rest[1] += dx * k
	var units [2]int
	for axis := range units {
		units[axis] = int(rest[axis]) // truncates toward zero
		rest[axis] -= float64(units[axis])
	}
	return units
}

// wheelEvents moves the pointer to (x, y) and rotates the wheel by units,
// where 120 is one notch (three lines in Windows). Positive is up, or right
// when horizontal. Each event carries at most 255 units in its 9-bit field.
func wheelEvents(dst []inputEvent, x, y, units int, horizontal bool) []inputEvent {
	x, y = max(0, min(x, 65535)), max(0, min(y, 65535))
	dst = append(dst, inputEvent{0x8001, 0x800, uint16(x), uint16(y)})
	axis := uint16(0x200) // PTRFLAGS_WHEEL
	if horizontal {
		axis = 0x400 // PTRFLAGS_HWHEEL
	}
	for units != 0 && len(dst) < 15 {
		n := max(-255, min(255, units))
		units -= n
		dst = append(dst, inputEvent{0x8001, axis | uint16(n)&0x1ff, uint16(x), uint16(y)})
	}
	return dst
}

func appendFastInput(dst []byte, events []inputEvent) ([]byte, error) {
	if len(events) == 0 || len(events) > 15 {
		return dst, errInput
	}
	start := len(dst)
	dst = append(dst, byte(len(events)<<2), 0)
	for _, e := range events {
		switch e.kind {
		case 4, 5:
			h := byte(0)
			if e.flags&0x8000 != 0 {
				h |= 1
			}
			if e.kind == 5 {
				dst = append(dst, h|0x80)
				dst = binary.LittleEndian.AppendUint16(dst, e.a)
			} else {
				if e.flags&0x100 != 0 {
					h |= 2
				}
				if e.flags&0x200 != 0 {
					h |= 4
				}
				dst = append(dst, h, byte(e.a))
			}
		case 0x8001, 0x8002:
			h := byte(0x20)
			if e.kind == 0x8002 {
				h = 0x40
			}
			dst = append(dst, h)
			dst = binary.LittleEndian.AppendUint16(dst, e.flags)
			dst = binary.LittleEndian.AppendUint16(dst, e.a)
			dst = binary.LittleEndian.AppendUint16(dst, e.b)
		case 0:
			dst = append(dst, 0x60|byte(e.flags&15))
		default:
			return dst[:start], errInput
		}
	}
	if len(dst)-start >= 128 {
		return dst[:start], errInput
	}
	dst[start+1] = byte(len(dst) - start)
	return dst, nil
}

func appendSlowInput(dst []byte, shareID uint32, user uint16, events []inputEvent) ([]byte, error) {
	if len(events) == 0 || len(events) > 15 {
		return dst, errInput
	}
	// Input body is fixed-size, so the header can wrap stack storage.
	var body [4 + 15*12]byte
	b := body[:4]
	binary.LittleEndian.PutUint16(b, uint16(len(events)))
	for _, e := range events {
		b = binary.LittleEndian.AppendUint32(b, 0)
		b = binary.LittleEndian.AppendUint16(b, e.kind)
		if e.kind == 0 {
			b = binary.LittleEndian.AppendUint16(b, 0)
			b = binary.LittleEndian.AppendUint32(b, uint32(e.flags))
		} else {
			b = binary.LittleEndian.AppendUint16(b, e.flags)
			b = binary.LittleEndian.AppendUint16(b, e.a)
			b = binary.LittleEndian.AppendUint16(b, e.b)
		}
	}
	return appendShareData(dst, shareID, user, 0x1c, b), nil
}
