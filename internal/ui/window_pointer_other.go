//go:build !darwin || ios

package ui

import (
	"image"

	"github.com/dyike/keel/ui/core"
)

func syncNativeTitlebarControls(core.WindowControls, image.Rectangle, image.Rectangle, float32) {}
