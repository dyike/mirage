package rfb

import (
	"image"
	"sync/atomic"
)

// Tracer receives optional diagnostic callbacks from the RFB client.
// When unset, all trace calls are no-ops.
type Tracer struct {
	Printf func(format string, args ...any)
	Video  func(event string, details any)
	Cursor func(stage string, img *image.RGBA, hot image.Point, raw []byte)
}

var activeTracer atomic.Pointer[Tracer]

// SetTracer installs optional diagnostic callbacks for RFB tracing.
func SetTracer(t Tracer) {
	if t.Printf == nil && t.Video == nil && t.Cursor == nil {
		activeTracer.Store(nil)
		return
	}
	cp := t
	activeTracer.Store(&cp)
}

func tracePrintf(format string, args ...any) {
	if t := activeTracer.Load(); t != nil && t.Printf != nil {
		t.Printf(format, args...)
	}
}

func traceVideo(event string, details any) {
	if t := activeTracer.Load(); t != nil && t.Video != nil {
		t.Video(event, details)
	}
}

func traceCursor(stage string, img *image.RGBA, hot image.Point, raw []byte) {
	if t := activeTracer.Load(); t != nil && t.Cursor != nil {
		t.Cursor(stage, img, hot, raw)
	}
}
