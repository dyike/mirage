package app

import (
	"log"
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/dyike/keel/ui/core"
	"golang.org/x/sys/windows"
)

var keyboardUser32 = windows.NewLazySystemDLL("user32.dll")

type nativeKeyboardEvent struct {
	sym        uint32
	down       bool
	generation uint64
}

// The hook owns a dedicated message thread. It only enqueues keys: no network,
// clipboard, rendering or synchronous cross-thread messaging. Local IME state
// and layout remain untouched because captured keys never reach them.
func newKeyboardCapture() *keyboardCapture {
	var target atomic.Uintptr
	var generation atomic.Uint64
	capture := &keyboardCapture{update: func(active bool) {
		generation.Add(1)
		target.Store(0)
		if active {
			w := windows.GetForegroundWindow()
			var pid uint32
			if _, err := windows.GetWindowThreadProcessId(w, &pid); err == nil && pid == windows.GetCurrentProcessId() {
				target.Store(uintptr(w))
			}
		}
	}}
	capture.start = func(deliver func(uint32, bool)) {
		queue := make(chan nativeKeyboardEvent, 1024)
		go func() {
			for ev := range queue {
				core.Update(func() {
					w := target.Load()
					if w != 0 && generation.Load() == ev.generation && uintptr(windows.GetForegroundWindow()) == w {
						deliver(ev.sym, ev.down)
					}
				})
			}
		}()
		go func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			defer close(queue)
			next := keyboardUser32.NewProc("CallNextHookEx")
			state := windowsKeyboardState{}
			var lastGeneration uint64
			callback := windows.NewCallback(func(code int, msg, data uintptr) uintptr {
				pass := func() uintptr { v, _, _ := next.Call(0, uintptr(code), msg, data); return v }
				if code != 0 {
					return pass()
				}
				k := (*struct {
					VK, Scan, Flags, Time uint32
					Extra                 uintptr
				})(unsafe.Pointer(data))
				down := msg == 0x100 || msg == 0x104
				currentGeneration := generation.Load()
				if currentGeneration != lastGeneration {
					state.reset()
					lastGeneration = currentGeneration
				}
				w := target.Load()
				active := w != 0 && uintptr(windows.GetForegroundWindow()) == w
				emit := func(sym uint32, down bool) {
					select {
					case queue <- nativeKeyboardEvent{sym, down, currentGeneration}:
					default:
						// Fail open instead of blocking the global keyboard hook.
						target.Store(0)
						failedGeneration := generation.Add(1)
						go func() {
							core.Update(func() {
								if generation.Load() == failedGeneration {
									deliver(0, false)
								}
							})
						}()
					}
				}
				vk := windowsPhysicalVK(k.VK, k.Scan, k.Flags)
				state.resumeModifiers(vk, active, emit)
				sym, consume := state.event(vk, down, active)
				if active && sym != 0 {
					emit(sym, down)
				}
				if !consume {
					return pass()
				}
				return 1
			})
			hook, _, err := keyboardUser32.NewProc("SetWindowsHookExW").Call(13, callback, 0, 0)
			if hook == 0 {
				log.Printf("remote keyboard capture unavailable: %v", err)
				return
			}
			defer keyboardUser32.NewProc("UnhookWindowsHookEx").Call(hook)
			var msg struct {
				HWND           uintptr
				Message        uint32
				WParam, LParam uintptr
				Time           uint32
				X, Y           int32
				Private        uint32
			}
			get := keyboardUser32.NewProc("GetMessageW")
			for {
				result, _, _ := get.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
				if int32(result) <= 0 {
					return
				}
			}
		}()
	}
	return capture
}
