package app

// UIKit's final hide notification may arrive after another presentation has
// begun. Only clear the cached keyboard inset if that hide is still current.
// All access is on UIKit's main thread.
type keyboardLayoutState struct {
	showing     bool
	pendingHide bool
}

func (s *keyboardLayoutState) willShow() {
	s.showing = true
	s.pendingHide = false
}

func (s *keyboardLayoutState) didShow() {
	s.showing = true
	s.pendingHide = false
}

func (s *keyboardLayoutState) frameChanged(visible bool) {
	if visible {
		s.showing = true
		s.pendingHide = false
	}
}

func (s *keyboardLayoutState) willHide() { s.showing = false }

func (s *keyboardLayoutState) didHide() bool {
	if s.showing {
		return false
	}
	s.pendingHide = true
	return true
}

func (s *keyboardLayoutState) takeHidden() bool {
	hidden := s.pendingHide && !s.showing
	s.pendingHide = false
	return hidden
}
