//go:build ios

package app

import "github.com/dyike/keel/ui/window"

func setAppearance(dark bool) {
	if dark {
		_ = window.SetNativeAppearance(window.AppearanceDark)
		return
	}
	_ = window.SetNativeAppearance(window.AppearanceLight)
}
