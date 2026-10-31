package ui

import "github.com/dyike/mirage/internal/rfb"

// RemoteHardwareKey runs on the UI loop; the bridge validates focus/generation.
func (a *App) RemoteHardwareKey(sym uint32, down bool) {
	s := a.sess
	if s == nil || s.connecting || a.settings != nil || a.editor != nil || a.prompt != nil || a.deleting != nil || a.certificate != nil ||
		(s.panel == "input" && s.inputSwitchEdit.open) || !s.screen.focused {
		return
	}
	scr := s.screen
	if sym == 0 {
		scr.releaseAll()
		return
	}
	if down && sym == ',' && (scr.nativeKeys[rfb.XKControlL] || scr.nativeKeys[rfb.XKControlL+1]) {
		scr.releaseAll()
		a.openSettings()
		return
	}
	scr.dismissSelection()
	if scr.nativeKeys == nil {
		scr.nativeKeys = make(map[uint32]bool)
	}
	if down {
		scr.nativeKeys[sym] = true
	} else {
		if !scr.nativeKeys[sym] {
			return
		}
		delete(scr.nativeKeys, sym)
	}
	scr.input.Key(sym, down)
}
