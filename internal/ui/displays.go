package ui

import (
	"image"

	"github.com/dyike/keel/gio/f32"
)

func (s *screen) displayBounds() image.Rectangle {
	b := image.Rect(0, 0, s.uiW, s.uiH)
	if crop := s.displayCrop.Intersect(b); !crop.Empty() {
		return crop
	}
	return b
}

// Standard RFB sends a complete desktop. Select a viewport locally, retaining
// its original origin for all pointer events; never send Apple's SetDisplay.
func (s *sessionView) applyDesktopSelection() {
	var crop image.Rectangle
	if s.displaySelected && s.desktop != nil {
		for _, d := range s.desktop.Screens {
			if d.ID == s.displayID {
				crop = d.Bounds
				break
			}
		}
		if crop.Empty() {
			s.displaySelected = false
		}
	}
	if crop == s.screen.displayCrop {
		return
	}
	s.screen.cancelTouch()
	if s.screen.buttons != 0 {
		s.screen.input.Pointer(0, s.screen.lastSent, false)
		s.screen.buttons = 0
	}
	s.screen.bubble = nil
	s.screen.scroll = f32.Point{}
	s.screen.displayCrop = crop
	s.screen.zoom, s.screen.pan = 1, f32.Point{}
	s.screen.keyboardOffset = 0
	s.screen.touch.cursorSet = false
	s.screen.transform(s.screen.viewSize)
}

// Choosing a local viewport never reconnects or changes the server's layout.
func (s *sessionView) saveDesktopSelection() {
	if s.a == nil || s.a.store == nil {
		return
	}
	profile, ok := s.a.store.Get(s.conn.ID)
	if !ok {
		return
	}
	profile.VNCDisplayID = nil
	if s.displaySelected {
		id := s.displayID
		profile.VNCDisplayID = &id
	}
	saved, err := s.a.store.Put(profile)
	if err != nil {
		s.notice = "Couldn't remember the selected display: " + err.Error()
		return
	}
	s.conn.VNCDisplayID = saved.VNCDisplayID
}
