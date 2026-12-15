//go:build ios

package app

import "github.com/dyike/keel/ui/window"

func haptic() { window.TriggerHaptic(window.HapticMedium) }
