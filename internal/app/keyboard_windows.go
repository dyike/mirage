package app

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	keyboardUser32             = windows.NewLazySystemDLL("user32.dll")
	keyboardPostMessage        = keyboardUser32.NewProc("PostMessageW")
	keyboardSendMessageTimeout = keyboardUser32.NewProc("SendMessageTimeoutW")
	keyboardIMEWindow          = windows.NewLazySystemDLL("imm32.dll").NewProc("ImmGetDefaultIMEWnd")
)

// Prefer direct input within the user's existing IME. Do not load or select a
// keyboard layout: the user can still switch Chinese/English in that same IME.
func newKeyboardCapture() *keyboardCapture {
	var ime, previous uintptr
	post := func(w, open uintptr) {
		if w != 0 {
			keyboardPostMessage.Call(w, 0x0283 /* WM_IME_CONTROL */, 6 /* IMC_SETOPENSTATUS */, open)
		}
	}
	return &keyboardCapture{update: func(active bool) {
		if !active {
			post(ime, previous)
			ime, previous = 0, 0
			return
		}
		w := windows.GetForegroundWindow()
		var pid uint32
		_, err := windows.GetWindowThreadProcessId(w, &pid)
		if err != nil || pid != windows.GetCurrentProcessId() {
			return
		}
		target, _, _ := keyboardIMEWindow.Call(uintptr(w))
		if target == 0 {
			return
		}
		var open uintptr
		// Bound the cross-thread query; a busy IME must not stall rendering.
		ok, _, _ := keyboardSendMessageTimeout.Call(target, 0x0283, 5 /* IMC_GETOPENSTATUS */, 0,
			2 /* SMTO_ABORTIFHUNG */, 50, uintptr(unsafe.Pointer(&open)))
		if ok == 0 {
			return
		}
		ime, previous = target, open
		post(ime, 0)
	}}
}
