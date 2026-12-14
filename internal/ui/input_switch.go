package ui

import (
	"strconv"
	"strings"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// Keep the saved-device form and session panel's choices in agreement.
func inputSwitchOptions(proto string) [][2]string {
	var keys []string
	switch proto {
	case connection.ProtocolMac:
		keys = []string{connection.InputSwitchCtrlSpace, connection.InputSwitchCtrlAltSpace, connection.InputSwitchCapsLock, connection.InputSwitchShift,
			connection.InputSwitchSuperSpace, connection.InputSwitchCtrlShift, connection.InputSwitchAltShift, connection.InputSwitchSuperShiftSpace}
	case connection.ProtocolRDP:
		keys = []string{connection.InputSwitchSuperSpace, connection.InputSwitchAltShift, connection.InputSwitchCtrlShift, connection.InputSwitchShift,
			connection.InputSwitchCtrlSpace, connection.InputSwitchCapsLock, connection.InputSwitchCtrlAltSpace, connection.InputSwitchSuperShiftSpace}
	default:
		// VNC does not identify the remote OS. Use the neutral Super name,
		// including common Linux desktop and input-method combinations.
		keys = []string{connection.InputSwitchSuperSpace, connection.InputSwitchCtrlSpace, connection.InputSwitchAltShift, connection.InputSwitchCtrlShift,
			connection.InputSwitchSuperShiftSpace, connection.InputSwitchCtrlAltSpace, connection.InputSwitchCapsLock, connection.InputSwitchShift}
	}
	options := make([][2]string, 0, len(keys))
	for _, value := range keys {
		options = append(options, [2]string{value, inputSwitchLabel(proto, value)})
	}
	return options
}

func inputSwitchKeys(key string) []uint32 {
	var keys []uint32
	for _, token := range connection.InputSwitchChord(key) {
		sym := map[string]uint32{"ctrl": rfb.XKControlL, "alt": rfb.XKAltL, "shift": rfb.XKShiftL, "super": rfb.XKSuperL,
			"right_alt": 0xffea, "right_super": 0xffec, "space": ' ', "caps_lock": rfb.XKCapsLock, "tab": rfb.XKTab, "enter": rfb.XKReturn, "escape": rfb.XKEscape, "backspace": rfb.XKBackSpace}[token]
		if sym == 0 {
			if len(token) == 1 {
				sym = uint32(token[0])
			} else if strings.HasPrefix(token, "f") {
				n, _ := strconv.Atoi(token[1:])
				sym = uint32(0xffbe + n - 1)
			}
		}
		keys = append(keys, sym)
	}
	return keys
}

func (s *screen) switchInput(key string) {
	s.releaseLatched()
	s.dismissSelection()
	s.chord(inputSwitchKeys(key)...)
}
