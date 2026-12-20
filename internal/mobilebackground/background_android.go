//go:build android

package mobilebackground

import (
	"errors"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/dyike/keel/gio/app"
	"github.com/ebitengine/purego"
)

var (
	cachedState   atomic.Int32
	cachedStateAt atomic.Int64
)

const stateCacheTTL = int64(200 * time.Millisecond)

// JNI calls stay on one attached thread and use MethodA's fixed jvalue ABI.
func withService(fn func(env, class, context uintptr) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	vm, context := app.JavaVM(), app.AppContext()
	if vm == 0 || context == 0 {
		return errors.New("Android session runtime unavailable")
	}
	bind := func(target any, receiver uintptr, index int) {
		table := *(*uintptr)(unsafe.Pointer(receiver))
		purego.RegisterFunc(target, *(*uintptr)(unsafe.Add(unsafe.Pointer(table), uintptr(index)*unsafe.Sizeof(uintptr(0)))))
	}
	var env uintptr
	var getEnv func(uintptr, *uintptr, int32) int32
	bind(&getEnv, vm, 6)
	status := getEnv(vm, &env, 0x10006)
	if status == -2 {
		var attach func(uintptr, *uintptr, uintptr) int32
		bind(&attach, vm, 4)
		status = attach(vm, &env, 0)
		if status == 0 {
			var detach func(uintptr) int32
			bind(&detach, vm, 5)
			defer detach(vm)
		}
	}
	if status != 0 || env == 0 {
		return errors.New("could not attach Android session thread")
	}
	var exception func(uintptr) uint8
	var clear func(uintptr)
	bind(&exception, env, 228)
	bind(&clear, env, 17)
	defer func() {
		if exception(env) != 0 {
			clear(env)
		}
	}()
	var push func(uintptr, int32) int32
	var pop func(uintptr, uintptr) uintptr
	bind(&push, env, 19)
	bind(&pop, env, 20)
	if push(env, 16) < 0 {
		return errors.New("Android session references unavailable")
	}
	defer pop(env, 0)
	var getClass func(uintptr, uintptr) uintptr
	var method func(uintptr, uintptr, string, string) uintptr
	var call func(uintptr, uintptr, uintptr, *uint64) uintptr
	var stringUTF func(uintptr, string) uintptr
	bind(&getClass, env, 31)
	bind(&method, env, 33)
	bind(&call, env, 36)
	bind(&stringUTF, env, 167)
	class := getClass(env, context)
	getLoader := method(env, class, "getClassLoader", "()Ljava/lang/ClassLoader;")
	if exception(env) != 0 || getLoader == 0 {
		return errors.New("Android class loader unavailable")
	}
	loader := call(env, context, getLoader, nil)
	if exception(env) != 0 || loader == 0 {
		return errors.New("Android class loader unavailable")
	}
	class = getClass(env, loader)
	load := method(env, class, "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;")
	if exception(env) != 0 || load == 0 {
		return errors.New("Android service loader unavailable")
	}
	name := stringUTF(env, "com.dyike.mirage.SessionService")
	if exception(env) != 0 || name == 0 {
		return errors.New("Android service name unavailable")
	}
	args := [1]uint64{uint64(name)}
	class = call(env, loader, load, &args[0])
	if exception(env) != 0 || class == 0 {
		return errors.New("Android session service missing from APK")
	}
	if err := fn(env, class, context); err != nil {
		return err
	}
	if exception(env) != 0 {
		return errors.New("Android background session operation failed")
	}
	return nil
}

func staticMethod(env, class uintptr, name, signature string) uintptr {
	var method func(uintptr, uintptr, string, string) uintptr
	table := *(*uintptr)(unsafe.Pointer(env))
	purego.RegisterFunc(&method, *(*uintptr)(unsafe.Add(unsafe.Pointer(table), 113*unsafe.Sizeof(uintptr(0)))))
	return method(env, class, name, signature)
}

func SetActive(active bool) error {
	cachedStateAt.Store(0)
	err := withService(func(env, class, context uintptr) error {
		method := staticMethod(env, class, "setActive", "(Landroid/content/Context;Z)V")
		if method == 0 {
			return errors.New("Android session service entry point unavailable")
		}
		var call func(uintptr, uintptr, uintptr, *uint64)
		table := *(*uintptr)(unsafe.Pointer(env))
		purego.RegisterFunc(&call, *(*uintptr)(unsafe.Add(unsafe.Pointer(table), 143*unsafe.Sizeof(uintptr(0)))))
		args := [2]uint64{uint64(context), 0}
		if active {
			args[1] = 1
		}
		call(env, class, method, &args[0])
		return nil
	})
	if err == nil && active {
		startObserver()
	}
	return err
}

func State() (background, expired bool) {
	s := rawState()
	return s&1 != 0, s&2 != 0
}

// Start after the first successful SetActive, when Gio has installed its
// application context. One attached thread sleeps in Java between transitions.
var androidObserver struct {
	sync.Mutex
	running bool
	handler func(bool, bool)
}

func SetOnChange(fn func(background, expired bool)) {
	androidObserver.Lock()
	androidObserver.handler = fn
	androidObserver.Unlock()
}

func startObserver() {
	androidObserver.Lock()
	defer androidObserver.Unlock()
	if androidObserver.running || androidObserver.handler == nil {
		return
	}
	androidObserver.running = true
	go func() {
		err := withService(observeState)
		androidObserver.Lock()
		androidObserver.running = false
		androidObserver.Unlock()
		if err != nil {
			log.Printf("Android lifecycle observer: %v", err)
		}
	}()
}

func observeState(env, class, _ uintptr) error {
	method := staticMethod(env, class, "awaitState", "(I)I")
	if method == 0 {
		return errors.New("Android lifecycle observer unavailable")
	}
	var await func(uintptr, uintptr, uintptr, *uint64) int32
	var exception func(uintptr) uint8
	table := *(*uintptr)(unsafe.Pointer(env))
	purego.RegisterFunc(&await, *(*uintptr)(unsafe.Add(unsafe.Pointer(table), 131*unsafe.Sizeof(uintptr(0)))))
	purego.RegisterFunc(&exception, *(*uintptr)(unsafe.Add(unsafe.Pointer(table), 228*unsafe.Sizeof(uintptr(0)))))
	previous := uint64(0xffffffff) // jint -1 requests the initial state
	for {
		state := await(env, class, method, &previous)
		if exception(env) != 0 {
			return errors.New("Android lifecycle observer interrupted")
		}
		previous = uint64(state)
		cachedStateAt.Store(0)
		androidObserver.Lock()
		fn := androidObserver.handler
		androidObserver.Unlock()
		if fn == nil {
			return nil
		}
		fn(state&1 != 0, state&2 != 0)
	}
}

func InPictureInPicture() bool {
	return rawState()&4 != 0
}

func rawState() (state int32) {
	now := time.Now().UnixNano()
	if at := cachedStateAt.Load(); at != 0 && now-at < stateCacheTTL {
		return cachedState.Load()
	}
	_ = withService(func(env, class, _ uintptr) error {
		method := staticMethod(env, class, "state", "()I")
		if method == 0 {
			return errors.New("Android session state unavailable")
		}
		var call func(uintptr, uintptr, uintptr, uintptr) int32
		table := *(*uintptr)(unsafe.Pointer(env))
		purego.RegisterFunc(&call, *(*uintptr)(unsafe.Add(unsafe.Pointer(table), 131*unsafe.Sizeof(uintptr(0)))))
		state = call(env, class, method, 0)
		return nil
	})
	cachedState.Store(state)
	cachedStateAt.Store(now)
	return
}

func ConfigurePictureInPicture(width, height int) {
	cachedStateAt.Store(0)
	_ = withService(func(env, class, context uintptr) error {
		method := staticMethod(env, class, "configurePictureInPicture", "(Landroid/content/Context;II)V")
		if method == 0 {
			return errors.New("Android PiP configuration unavailable")
		}
		var call func(uintptr, uintptr, uintptr, *uint64)
		table := *(*uintptr)(unsafe.Pointer(env))
		purego.RegisterFunc(&call, *(*uintptr)(unsafe.Add(unsafe.Pointer(table), 143*unsafe.Sizeof(uintptr(0)))))
		args := [3]uint64{uint64(context), uint64(uint32(width)), uint64(uint32(height))}
		call(env, class, method, &args[0])
		return nil
	})
}

func EnterPictureInPicture(width, height int) bool {
	cachedStateAt.Store(0)
	err := withService(func(env, class, context uintptr) error {
		method := staticMethod(env, class, "enterPictureInPicture", "(Landroid/content/Context;II)V")
		if method == 0 {
			return errors.New("Android PiP entry unavailable")
		}
		var call func(uintptr, uintptr, uintptr, *uint64)
		table := *(*uintptr)(unsafe.Pointer(env))
		purego.RegisterFunc(&call, *(*uintptr)(unsafe.Add(unsafe.Pointer(table), 143*unsafe.Sizeof(uintptr(0)))))
		args := [3]uint64{uint64(context), uint64(uint32(width)), uint64(uint32(height))}
		call(env, class, method, &args[0])
		return nil
	})
	return err == nil
}

func PushPictureInPictureBuffer(uintptr) {}

func StopPictureInPicture() {}

func PushPictureInPictureRGBA([]byte, int, int, int) {}

func SetAutoPictureInPicture(bool) {}

// SelectionHaptic plays a short native tick. Missing runtime support is optional.
func SelectionHaptic() {
	_ = withService(func(env, class, context uintptr) error {
		method := staticMethod(env, class, "selectionHaptic", "(Landroid/content/Context;)V")
		if method == 0 {
			return errors.New("Android haptic entry point unavailable")
		}
		var call func(uintptr, uintptr, uintptr, *uint64)
		table := *(*uintptr)(unsafe.Pointer(env))
		purego.RegisterFunc(&call, *(*uintptr)(unsafe.Add(unsafe.Pointer(table), 143*unsafe.Sizeof(uintptr(0)))))
		args := [1]uint64{uint64(context)}
		call(env, class, method, &args[0])
		return nil
	})
}
