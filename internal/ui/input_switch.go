package ui

import (
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/rfb"
)

// Keep the saved-device form and session panel's choices in agreement.
func inputSwitchOptions(proto string) [][2]string {
	superSpace := "Win+Space"
	if proto == connection.ProtocolMac {
		superSpace = "⌘+Space"
	}
	return [][2]string{
		{connection.InputSwitchCtrlSpace, "Ctrl+Space"},
		{connection.InputSwitchSuperSpace, superSpace},
		{connection.InputSwitchCapsLock, "Caps Lock"},
		{connection.InputSwitchShift, "Shift"},
	}
}

func inputSwitchKeys(key string) []uint32 {
	switch key {
	case connection.InputSwitchCtrlSpace:
		return []uint32{rfb.XKControlL, ' '}
	case connection.InputSwitchSuperSpace:
		return []uint32{rfb.XKSuperL, ' '}
	case connection.InputSwitchCapsLock:
		return []uint32{rfb.XKCapsLock}
	case connection.InputSwitchShift:
		return []uint32{rfb.XKShiftL}
	}
	return nil
}

func (s *screen) switchInput(key string) {
	s.releaseLatched()
	s.dismissSelection()
	s.chord(inputSwitchKeys(key)...)
}
