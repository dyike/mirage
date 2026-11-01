package app

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// The primary work area belongs to the current Windows session. On an iPad
// RDP session it can be much smaller than the development machine's display.
func initialWindowSize(width, height int) (int, int) {
	user32 := windows.NewLazySystemDLL("user32.dll")
	var area struct{ left, top, right, bottom int32 }
	const spiGetWorkArea = 0x0030
	ok, _, _ := user32.NewProc("SystemParametersInfoW").Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&area)), 0)
	if ok == 0 || area.right <= area.left || area.bottom <= area.top {
		return width, height
	}
	dpi := uintptr(96)
	getDPI := user32.NewProc("GetDpiForSystem")
	if getDPI.Find() == nil {
		if value, _, _ := getDPI.Call(); value > 0 {
			dpi = value
		}
	}
	return min(width, int(area.right-area.left)*96/int(dpi)), min(height, int(area.bottom-area.top)*96/int(dpi))
}
