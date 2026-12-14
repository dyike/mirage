package ui

import "github.com/dyike/mirage/pkg/protocol/rdp"

func rdpStreamDescription(g rdp.GraphicsStats) string {
	if g.Encoding != "" && g.Encoding != "H.264" {
		return "RDPGFX · " + g.Encoding
	}
	if g.HardwareDecoders > 0 {
		return "RDPGFX · H.264 hardware decode"
	}
	if g.SoftwareDecoders > 0 {
		return "RDPGFX · H.264 software decode"
	}
	if g.UnknownDecoders > 0 {
		return "RDPGFX · H.264 (hardware unverified)"
	}
	if g.Encoding == "H.264" {
		return "RDPGFX · H.264"
	}
	if g.Version == 0 {
		return "RDP · Bitmap graphics"
	}
	return "RDPGFX · CPU graphics"
}
