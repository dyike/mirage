//go:build !ios

package app

// scanQR is nil: only iOS has a camera scanner. Elsewhere configurations
// are pasted.
var scanQR func(done func(text string, err error))
