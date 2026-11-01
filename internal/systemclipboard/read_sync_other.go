//go:build !ios

package systemclipboard

import "github.com/dyike/mirage/internal/clip"

func ReadForSync() (clip.Content, error) { return Read() }
