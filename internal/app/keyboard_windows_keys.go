package app

import "github.com/dyike/mirage/pkg/protocol/rfb"

// VK state is owned exclusively by the hook thread. A captured physical down
// consumes its matching up, including after focus leaves the remote canvas.
type windowsKeyboardState struct {
	held       [256]uint32
	suppressed [256]bool
	physical   [256]bool
	localUp    [256]bool // Resumed modifiers already delivered their down locally.
}

var windowsModifierVKs = [...]uint32{0x10, 0xa0, 0xa1, 0x11, 0xa2, 0xa3, 0x12, 0xa4, 0xa5, 0x5b, 0x5c}

// The hook also sees local presses. If a modifier was held before the canvas
// acquired focus, send its down before the first captured key. Previously the
// letter was captured alone, so holding Ctrl while clicking back into Terminal
// turned Ctrl+C into plain c. Suppressed keys from an earlier capture must still
// wait for their physical release instead of migrating to another session.
func (s *windowsKeyboardState) resumeModifiers(vk uint32, active bool, emit func(uint32, bool)) {
	if !active {
		return
	}
	for _, modifier := range windowsModifierVKs {
		if modifier != vk && s.physical[modifier] && s.held[modifier] == 0 && !s.suppressed[modifier] {
			if sym, _ := s.event(modifier, true, true); sym != 0 {
				s.localUp[modifier] = true
				emit(sym, true)
			}
		}
	}
}

// Old held keys cannot migrate into a new focus/session. Releases of captured
// physical presses stay swallowed; resumed local modifiers keep their local up.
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
	s.physical[vk] = down
	consume := true
	if !down && s.localUp[vk] {
		// Windows saw this modifier's original local down. It must also see
		// its up, even though the resumed remote chord needs that release too.
		consume, s.localUp[vk] = false, false
	}
	if s.suppressed[vk] {
		if !down {
			s.suppressed[vk] = false
		}
		return 0, consume
	}
	if sym := s.held[vk]; sym != 0 {
		if !down {
			s.held[vk] = 0
		}
		if !active {
			return 0, consume
		}
		return sym, consume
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

// Normalize physical US keys before tracking down/up state. vkCode follows the
// local layout (for example AZERTY or Dvorak); scanCode identifies the key's
// position even when a local IME is selected. Unknown/media and synthetic keys
// without a scan code retain their virtual key.
func windowsPhysicalVK(vk, scan, flags uint32) uint32 {
	if flags&1 != 0 { // LLKHF_EXTENDED
		switch scan {
		case 0x1d:
			return 0xa3 // right Control
		case 0x38:
			return 0xa5 // right Alt
		case 0x5b:
			return 0x5b // left Windows / Command
		case 0x5c:
			return 0x5c // right Windows / Command
		}
		return vk // navigation/keypad scans overlap the non-extended keypad
	}
	if scan < uint32(len(windowsUSScanVK)) && windowsUSScanVK[scan] != 0 {
		return windowsUSScanVK[scan]
	}
	return vk
}

var windowsUSScanVK = [128]uint32{
	0x02: '1', 0x03: '2', 0x04: '3', 0x05: '4', 0x06: '5',
	0x07: '6', 0x08: '7', 0x09: '8', 0x0a: '9', 0x0b: '0',
	0x0c: 0xbd, 0x0d: 0xbb,
	0x10: 'Q', 0x11: 'W', 0x12: 'E', 0x13: 'R', 0x14: 'T',
	0x15: 'Y', 0x16: 'U', 0x17: 'I', 0x18: 'O', 0x19: 'P',
	0x1a: 0xdb, 0x1b: 0xdd, 0x1d: 0xa2,
	0x1e: 'A', 0x1f: 'S', 0x20: 'D', 0x21: 'F', 0x22: 'G',
	0x23: 'H', 0x24: 'J', 0x25: 'K', 0x26: 'L',
	0x27: 0xba, 0x28: 0xde, 0x29: 0xc0, 0x2a: 0xa0, 0x2b: 0xdc,
	0x2c: 'Z', 0x2d: 'X', 0x2e: 'C', 0x2f: 'V', 0x30: 'B',
	0x31: 'N', 0x32: 'M', 0x33: 0xbc, 0x34: 0xbe, 0x35: 0xbf,
	0x36: 0xa1, 0x38: 0xa4, 0x39: 0x20, 0x56: 0xe2,
}
