//go:build !ios

package systemclipboard

import "github.com/dyike/mirage/pkg/clip"

func ReadForSync() (clip.Content, error) { return Read() }

func Revision() (int, bool) { return 0, false }
