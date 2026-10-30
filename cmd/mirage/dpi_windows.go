package main

import (
	"log"

	"golang.org/x/sys/windows"
)

func init() {
	// Gio opts its window thread into per-monitor DPI awareness, but that
	// leaves the process default unaware. Set the default before creating
	// windows so captured mouse input and other threads use physical pixels
	// too, rather than mixing virtualized and physical screen coordinates.
	setDPI := windows.NewLazySystemDLL("user32.dll").NewProc("SetProcessDpiAwarenessContext")
	if err := setDPI.Find(); err != nil {
		log.Printf("DPI awareness: %v", err)
		return
	}
	const perMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
	if ok, _, err := setDPI.Call(perMonitorV2); ok == 0 && err != windows.ERROR_ACCESS_DENIED {
		// Access denied means a manifest or the host already set the default.
		log.Printf("DPI awareness: %v", err)
	}
}
