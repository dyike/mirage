//go:build !ios

package systemclipboard

import "github.com/dyike/mirage/internal/clip"

func ReadForSync() (clip.Content, error) { return Read() }

func Revision() (int, bool) { return 0, false }
