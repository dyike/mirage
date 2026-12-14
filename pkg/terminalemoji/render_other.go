//go:build !android && !darwin && !ios

package terminalemoji

import "image"

func Render(text string, size, width, height int) image.Image { return nil }
