package ui

import "github.com/dyike/mirage/pkg/protocol/rfb"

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
	if down && sym == ',' && (scr.nativeKeys[rfb.XKControlL] != 0 || scr.nativeKeys[rfb.XKControlL+1] != 0) {
		scr.releaseAll()
		a.openSettings()
		return
	}
	scr.dismissSelection()
	remote := scr.nativeKeys[sym]
	if remote == 0 {
		if !down {
			return
		}
		if scr.nativeKeys == nil {
			scr.nativeKeys = make(map[uint32]uint32)
		}
		remote = scr.mapNativeKey(sym)
		scr.nativeKeys[sym] = remote
	} else if !down {
		delete(scr.nativeKeys, sym)
	}
	scr.input.Key(remote, down)
}

func (s *screen) mapNativeKey(sym uint32) uint32 {
	if s.swapAltCommand {
		switch sym {
		case rfb.XKAltL, rfb.XKAltL + 1:
			return rfb.XKSuperL + (sym - rfb.XKAltL)
		case rfb.XKSuperL, rfb.XKSuperL + 1:
			return rfb.XKAltL + (sym - rfb.XKSuperL)
		}
	}
	return sym
}
