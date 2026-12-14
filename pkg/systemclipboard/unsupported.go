//go:build !darwin && !windows && !linux && !freebsd && !openbsd && !netbsd && !android && !ios

package systemclipboard

import "github.com/dyike/mirage/pkg/clip"

func Read() (clip.Content, error) { return clip.Content{}, clip.ErrUnsupported }
func Write(clip.Content) error    { return clip.ErrUnsupported }
