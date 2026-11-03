//go:build !ios && !android

package app

// haptic is nil: desktops have no Taptic Engine for touch selection.
var haptic func()
