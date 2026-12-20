package skydive

import (
	"image"
	"time"

	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// Command has already passed wire validation. Points and deltas are in
// remote framebuffer pixels. Key transitions include all modifier releases.
type Command struct {
	Kind, Text string
	Button     uint8
	Count      int
	End, Delta image.Point
	Keys       []rfb.Key
	Chord      string
	Wait       time.Duration
}
