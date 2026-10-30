package main

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestProcessUsesPerMonitorDPI(t *testing.T) {
	var awareness uint32
	getDPI := windows.NewLazySystemDLL("shcore.dll").NewProc("GetProcessDpiAwareness")
	result, _, _ := getDPI.Call(0, uintptr(unsafe.Pointer(&awareness)))
	if result != 0 {
		t.Fatalf("GetProcessDpiAwareness HRESULT=%#x", result)
	}
	if awareness != 2 { // PROCESS_PER_MONITOR_DPI_AWARE
		t.Fatalf("process DPI awareness=%d, want per-monitor (2)", awareness)
	}
}
