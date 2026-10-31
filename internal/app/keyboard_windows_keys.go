package app

import "github.com/dyike/mirage/internal/rfb"

// VK state is owned exclusively by the hook thread. A captured down always
// consumes its matching up, including after focus leaves the remote canvas.
type windowsKeyboardState struct {
	held       [256]uint32
	suppressed [256]bool
}

// Old held keys cannot migrate into a new focus/session. Their releases are
// still swallowed, since the local application never received their presses.
func (s *windowsKeyboardState) reset() {
	for vk, sym := range s.held {
		if sym != 0 {
			s.suppressed[vk], s.held[vk] = true, 0
		}
	}
}

func (s *windowsKeyboardState) event(vk uint32, down, active bool) (uint32, bool) {
	if vk >= uint32(len(s.held)) {
		return 0, false
	}
	if s.suppressed[vk] {
		if !down {
			s.suppressed[vk] = false
		}
		return 0, true
	}
	if sym := s.held[vk]; sym != 0 {
		if !down {
			s.held[vk] = 0
		}
		if !active {
			return 0, true
		}
		return sym, true
	}
	if !active || !down {
		return 0, false
	}
	shift := s.held[0xa0] != 0 || s.held[0xa1] != 0 || s.held[0x10] != 0
	sym := windowsKeySym(vk, shift)
	if sym == 0 {
		return 0, false
	}
	s.held[vk] = sym
	return sym, true
}

func windowsKeySym(vk uint32, shift bool) uint32 {
	if vk > 255 {
		return 0
	}
	if vk >= 'A' && vk <= 'Z' {
		if shift {
			return vk
		}
		return vk + 'a' - 'A'
	}
	if vk >= '0' && vk <= '9' {
		if shift {
			return uint32(")!@#$%^&*("[vk-'0'])
		}
		return vk
	}
	if vk >= 0x70 && vk <= 0x87 {
		return rfb.XKF1 + vk - 0x70
	}
	if vk >= 0x60 && vk <= 0x69 {
		return 0xffb0 + vk - 0x60
	}
	if pair := windowsPunctuation[vk]; pair != "" {
		if shift {
			return uint32(pair[1])
		}
		return uint32(pair[0])
	}
	return windowsSpecialKeys[vk]
}

var windowsPunctuation = [256]string{0xba: ";:", 0xbb: "=+", 0xbc: ",<", 0xbd: "-_", 0xbe: ".>", 0xbf: "/?", 0xc0: "`~", 0xdb: "[{", 0xdc: "\\|", 0xdd: "]}", 0xde: "'\"", 0xe2: "\\|"}

var windowsSpecialKeys = [256]uint32{
	0x08: rfb.XKBackSpace, 0x09: rfb.XKTab, 0x0d: rfb.XKReturn,
	0x10: rfb.XKShiftL, 0xa0: rfb.XKShiftL, 0xa1: rfb.XKShiftL + 1,
	0x11: rfb.XKControlL, 0xa2: rfb.XKControlL, 0xa3: rfb.XKControlL + 1,
	0x12: rfb.XKAltL, 0xa4: rfb.XKAltL, 0xa5: rfb.XKAltL + 1,
	0x5b: rfb.XKSuperL, 0x5c: rfb.XKSuperL + 1,
	0x14: rfb.XKCapsLock, 0x1b: rfb.XKEscape, 0x20: ' ',
	0x21: rfb.XKPageUp, 0x22: rfb.XKPageDown, 0x23: rfb.XKEnd, 0x24: rfb.XKHome,
	0x25: rfb.XKLeft, 0x26: rfb.XKUp, 0x27: rfb.XKRight, 0x28: rfb.XKDown,
	0x2d: rfb.XKInsert, 0x2e: rfb.XKDelete, 0x2c: 0xff61, 0x13: 0xff13,
	0x90: 0xff7f, 0x91: 0xff14, 0x5d: 0xff67,
	0x6a: 0xffaa, 0x6b: 0xffab, 0x6d: 0xffad, 0x6e: 0xffae, 0x6f: 0xffaf,
}
