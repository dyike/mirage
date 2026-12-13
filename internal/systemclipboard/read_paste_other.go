//go:build ios || android || (!darwin && !windows && !linux && !freebsd && !openbsd && !netbsd)

package systemclipboard

import "github.com/dyike/mirage/internal/clip"

func ReadForPaste() ([]clip.Content, error) {
	content, err := Read()
	if err != nil {
		return nil, err
	}
	if content.MIME != clip.Text && content.MIME != clip.PNG {
		content, err = content.Normalize()
		if err != nil {
			return nil, err
		}
	}
	return []clip.Content{content}, nil
}
