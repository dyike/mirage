package systemclipboard

import (
	"errors"

	"github.com/dyike/mirage/internal/clip"
)

// ErrPasteRequired keeps background synchronization from requesting permission
// to inspect content copied in another app. An explicit paste may read it.
var ErrPasteRequired = errors.New("clipboard requires an explicit paste")

// Accessed on UIKit's main thread. A revision identifies content previously
// read by an explicit paste or written by Mirage, without reading it again.
type clipboardSnapshot struct {
	revision int
	known    bool
	content  clip.Content
}

func (s *clipboardSnapshot) remember(revision int, content clip.Content) {
	s.revision, s.known, s.content = revision, true, content.Clone()
}

func (s *clipboardSnapshot) recall(revision int, empty bool) (clip.Content, error) {
	if empty {
		*s = clipboardSnapshot{}
		return clip.Content{}, clip.ErrEmpty
	}
	if !s.known || revision != s.revision {
		*s = clipboardSnapshot{}
		return clip.Content{}, ErrPasteRequired
	}
	return s.content.Clone(), nil
}
