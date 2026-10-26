package app

import (
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/dyike/keel/gio/io/key"
)

var iosNamedHardwareKeys = map[uint32]key.Name{
	0x28: key.NameReturn,
	0x29: key.NameEscape,
	0x2a: key.NameDeleteBackward,
	0x2b: key.NameTab,
	0x2c: key.NameSpace,
	0x39: "CapsLock",
	0x49: "Insert",
	0x4a: key.NameHome,
	0x4b: key.NamePageUp,
	0x4c: key.NameDeleteForward,
	0x4d: key.NameEnd,
	0x4e: key.NamePageDown,
	0x4f: key.NameRightArrow,
	0x50: key.NameLeftArrow,
	0x51: key.NameDownArrow,
	0x52: key.NameUpArrow,
	0x58: key.NameEnter,
	0xe0: key.NameCtrl,
	0xe1: key.NameShift,
	0xe2: key.NameAlt,
	0xe3: key.NameCommand,
	0xe4: key.NameCtrl,
	0xe5: key.NameShift,
	0xe6: key.NameAlt,
	0xe7: key.NameCommand,
}

// UIKit reports USB HID usage codes for physical keyboards. Keep this
// conversion independent of UIKit so it is covered by ordinary Go tests.
func iosHardwareKeyName(usage uint32, characters string) (key.Name, bool) {
	if usage >= 0x3a && usage <= 0x45 { // F1 ... F12
		return key.Name("F" + strconv.Itoa(int(usage-0x3a+1))), true
	}
	if usage >= 0x68 && usage <= 0x73 { // F13 ... F24
		return key.Name("F" + strconv.Itoa(int(usage-0x68+13))), true
	}
	if name, ok := iosNamedHardwareKeys[usage]; ok {
		return name, true
	}
	r, size := utf8.DecodeRuneInString(characters)
	if r == utf8.RuneError || size != len(characters) || !unicode.IsPrint(r) {
		return "", false
	}
	return key.Name(unicode.ToUpper(r)), true
}

func iosHardwareModifiers(flags uintptr) key.Modifiers {
	var modifiers key.Modifiers
	if flags&(1<<17) != 0 { // UIKeyModifierShift
		modifiers |= key.ModShift
	}
	if flags&(1<<18) != 0 { // UIKeyModifierControl
		modifiers |= key.ModCtrl
	}
	if flags&(1<<19) != 0 { // UIKeyModifierAlternate
		modifiers |= key.ModAlt
	}
	if flags&(1<<20) != 0 { // UIKeyModifierCommand
		modifiers |= key.ModCommand
	}
	return modifiers
}

func iosCaptureRawKey(usage uint32, flags uintptr, composing bool) bool {
	// Control-Space (and Control-Shift-Space) switches the local iPad input
	// language. Let UIKit handle it instead of turning it into a remote key.
	const control = 1 << 18
	const shift = 1 << 17
	const alphaShift = 1 << 16
	if usage == 0x2c && flags&control != 0 && flags & ^uintptr(control|shift|alphaShift) == 0 {
		return false
	}
	// Keep unmodified printable keys on UITextView's input path. That path
	// preserves dead keys and Chinese/Japanese composition, then emits only
	// committed text. Shortcuts and non-text keys need raw down/up events.
	// Option is intentionally treated as a remote modifier, so Option-based
	// local character entry is unavailable while the remote surface is focused.
	const shortcutModifiers = 1<<18 | 1<<19 | 1<<20 // Control, Option, Command
	if flags&shortcutModifiers != 0 {
		return true
	}
	if composing {
		return false
	}
	if usage >= 0x04 && usage <= 0x27 || usage >= 0x2d && usage <= 0x38 || usage == 0x64 {
		return false // letters, digits and punctuation
	}
	return usage != 0x2c // Space
}
