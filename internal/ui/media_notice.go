package ui

// mediaFallbackNotice tells the user that Auto quality left the
// high-performance stream for standard pictures, and why.
func mediaFallbackNotice(why string) string {
	return "High-performance stream unavailable (" + why + "). Showing the standard picture instead."
}
