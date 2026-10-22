//go:build !rdp_preview

package ui

// Keep normal builds gated until Windows graphics and performance acceptance.
const rdpPreviewEnabled = false
