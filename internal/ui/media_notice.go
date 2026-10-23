package ui

import "strings"

// mediaFallbackNotice tells the user that Auto quality left the
// high-performance stream for standard pictures, and why.
func mediaFallbackNotice(why string) string {
	if strings.Contains(why, "busy: another viewer has the media stream") {
		return "The Mac reports that another viewer is using high-performance streaming. Close that viewer's connection, then use Refresh to retry. Standard picture is active."
	}
	return "High-performance stream unavailable (" + why + "). Standard picture is active. Use Refresh to retry."
}
