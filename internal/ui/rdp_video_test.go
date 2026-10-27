package ui

import (
	"github.com/dyike/mirage/internal/rdp"
	"strings"
	"testing"
)

func TestRDPStreamDescriptionSeparatesDecodeFromPresentation(t *testing.T) {
	for _, tc := range []struct {
		stats rdp.GraphicsStats
		want  string
	}{
		{rdp.GraphicsStats{}, "CPU graphics"},
		{rdp.GraphicsStats{HardwareDecoders: 1}, "hardware decode"},
		{rdp.GraphicsStats{SoftwareDecoders: 1}, "software decode"},
		{rdp.GraphicsStats{UnknownDecoders: 1}, "hardware unverified"},
	} {
		if got := rdpStreamDescription(tc.stats); !strings.Contains(got, tc.want) {
			t.Fatalf("%q want %q", got, tc.want)
		}
	}
}
