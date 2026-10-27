package ui

import "github.com/dyike/mirage/internal/rdp"

func rdpStreamDescription(g rdp.GraphicsStats) string {
	if g.HardwareDecoders > 0 {
		return "RDPGFX · H.264 hardware decode"
	}
	if g.SoftwareDecoders > 0 {
		return "RDPGFX · H.264 software decode"
	}
	if g.UnknownDecoders > 0 {
		return "RDPGFX · H.264 (hardware unverified)"
	}
	return "RDPGFX · CPU graphics"
}
