package app

import (
	"os"
	"runtime/debug"
)

// tuneGC lowers the garbage collector's headroom unless GOGC is set. The
// live heap is mostly framebuffer pixels (tens of MB for a 5K screen), and
// with the default GOGC=100 the heap grows by as much again before a
// collection. Pixel buffers hold no pointers, so collecting more often
// costs little CPU.
func tuneGC() {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(25)
	}
}

// startProfiler is replaced in builds tagged pprof (profile.go).
var startProfiler = func() {}
