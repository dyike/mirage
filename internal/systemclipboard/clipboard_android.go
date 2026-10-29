//go:build android

package systemclipboard

import (
	"errors"
	"runtime"
	"unsafe"

	"github.com/dyike/keel/gio/app"
	"github.com/dyike/mirage/internal/clip"
	"github.com/ebitengine/purego"
)

// The JNI function-table ABI is stable across API levels. MethodA calls use
// jvalue arrays, avoiding C varargs. Every operation stays on one OS thread.
type clipboardJNI struct {
	vm, env          uintptr
	attached, frame  bool
	detach           func(uintptr) int32
	pop              func(uintptr, uintptr) uintptr
	exception        func(uintptr) uint8
	clear            func(uintptr)
	getClass         func(uintptr, uintptr) uintptr
	method           func(uintptr, uintptr, string, string) uintptr
	staticMethod     func(uintptr, uintptr, string, string) uintptr
	callObject       func(uintptr, uintptr, uintptr, *uint64) uintptr
	callStaticObject func(uintptr, uintptr, uintptr, *uint64) uintptr
	callStaticVoid   func(uintptr, uintptr, uintptr, *uint64)
	newString        func(uintptr, string) uintptr
	arrayLength      func(uintptr, uintptr) int32
	newBytes         func(uintptr, int32) uintptr
	getBytes         func(uintptr, uintptr, int32, int32, unsafe.Pointer)
	setBytes         func(uintptr, uintptr, int32, int32, unsafe.Pointer)
}

func bindJNI(function any, receiver uintptr, index int) {
	table := *(*uintptr)(unsafe.Pointer(receiver))
	address := *(*uintptr)(unsafe.Add(unsafe.Pointer(table), uintptr(index)*unsafe.Sizeof(uintptr(0))))
	purego.RegisterFunc(function, address)
}

func newClipboardJNI() (*clipboardJNI, error) {
	runtime.LockOSThread()
	j := &clipboardJNI{vm: app.JavaVM()}
	if j.vm == 0 {
		runtime.UnlockOSThread()
		return nil, errors.New("Android clipboard runtime unavailable")
	}
	var getEnv func(uintptr, *uintptr, int32) int32
	bindJNI(&getEnv, j.vm, 6)
	bindJNI(&j.detach, j.vm, 5)
	status := getEnv(j.vm, &j.env, 0x00010006)
	if status == -2 { // JNI_EDETACHED
		var attach func(uintptr, *uintptr, uintptr) int32
		bindJNI(&attach, j.vm, 4)
		status = attach(j.vm, &j.env, 0)
		j.attached = status == 0
	}
	if status != 0 || j.env == 0 {
		j.close()
		return nil, errors.New("could not attach Android clipboard thread")
	}
	bindJNI(&j.pop, j.env, 20)
	bindJNI(&j.exception, j.env, 228)
	bindJNI(&j.clear, j.env, 17)
	var push func(uintptr, int32) int32
	bindJNI(&push, j.env, 19)
	if push(j.env, 32) < 0 {
		j.close()
		return nil, errors.New("could not allocate Android clipboard references")
	}
	j.frame = true
	bindJNI(&j.getClass, j.env, 31)
	bindJNI(&j.method, j.env, 33)
	bindJNI(&j.staticMethod, j.env, 113)
	bindJNI(&j.callObject, j.env, 36)
	bindJNI(&j.callStaticObject, j.env, 116)
	bindJNI(&j.callStaticVoid, j.env, 143)
	bindJNI(&j.newString, j.env, 167)
	bindJNI(&j.arrayLength, j.env, 171)
	bindJNI(&j.newBytes, j.env, 176)
	bindJNI(&j.getBytes, j.env, 200)
	bindJNI(&j.setBytes, j.env, 208)
	return j, nil
}

func (j *clipboardJNI) close() {
	if j.env != 0 && j.exception != nil {
		if j.exception(j.env) != 0 {
			j.clear(j.env)
		}
		if j.frame {
			j.pop(j.env, 0)
		}
	}
	if j.attached {
		j.detach(j.vm)
	}
	runtime.UnlockOSThread()
}

func (j *clipboardJNI) valid(value uintptr) bool { return j.exception(j.env) == 0 && value != 0 }

func (j *clipboardJNI) bridge() uintptr {
	context := app.AppContext()
	if context == 0 {
		return 0
	}
	cls := j.getClass(j.env, context)
	if !j.valid(cls) {
		return 0
	}
	get := j.method(j.env, cls, "getClassLoader", "()Ljava/lang/ClassLoader;")
	if !j.valid(get) {
		return 0
	}
	loader := j.callObject(j.env, context, get, nil)
	if !j.valid(loader) {
		return 0
	}
	cls = j.getClass(j.env, loader)
	if !j.valid(cls) {
		return 0
	}
	load := j.method(j.env, cls, "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;")
	if !j.valid(load) {
		return 0
	}
	name := j.newString(j.env, "com.dyike.mirage.ClipboardProvider")
	if !j.valid(name) {
		return 0
	}
	args := [1]uint64{uint64(name)}
	cls = j.callObject(j.env, loader, load, &args[0])
	if !j.valid(cls) {
		return 0
	}
	return cls
}

func Read() (clip.Content, error) {
	j, err := newClipboardJNI()
	if err != nil {
		return clip.Content{}, err
	}
	defer j.close()
	cls := j.bridge()
	if cls == 0 {
		return clip.Content{}, errors.New("Android clipboard helper unavailable")
	}
	method := j.staticMethod(j.env, cls, "read", "(Landroid/content/Context;)[B")
	if !j.valid(method) {
		return clip.Content{}, errors.New("Android clipboard reader unavailable")
	}
	args := [1]uint64{uint64(app.AppContext())}
	array := j.callStaticObject(j.env, cls, method, &args[0])
	if j.exception(j.env) != 0 {
		return clip.Content{}, errors.New("Android clipboard read failed")
	}
	if array == 0 {
		return clip.Content{}, clip.ErrUnsupported
	}
	size := j.arrayLength(j.env, array)
	if size < 1 || size > clip.MaxBytes+1 {
		return clip.Content{}, errors.New("invalid Android clipboard size")
	}
	data := make([]byte, int(size))
	j.getBytes(j.env, array, 0, size, unsafe.Pointer(unsafe.SliceData(data)))
	if j.exception(j.env) != 0 {
		return clip.Content{}, errors.New("Android clipboard read failed")
	}
	mime := clip.Text
	if data[0] == 0 {
		return clip.Content{}, clip.ErrEmpty
	}
	if data[0] == 2 {
		mime = clip.PNG
	} else if data[0] != 1 {
		return clip.Content{}, clip.ErrUnsupported
	}
	return clip.Content{MIME: mime, Data: data[1:]}, nil
}

func Write(content clip.Content) error {
	content, err := content.Normalize()
	if err != nil {
		return err
	}
	j, err := newClipboardJNI()
	if err != nil {
		return err
	}
	defer j.close()
	cls := j.bridge()
	if cls == 0 {
		return errors.New("Android clipboard helper unavailable")
	}
	method := j.staticMethod(j.env, cls, "write", "(Landroid/content/Context;I[B)V")
	if !j.valid(method) {
		return errors.New("Android clipboard writer unavailable")
	}
	array := j.newBytes(j.env, int32(len(content.Data)))
	if !j.valid(array) {
		return errors.New("clipboard allocation failed")
	}
	if len(content.Data) > 0 {
		j.setBytes(j.env, array, 0, int32(len(content.Data)), unsafe.Pointer(unsafe.SliceData(content.Data)))
	}
	if j.exception(j.env) != 0 {
		return errors.New("Android clipboard write failed")
	}
	kind := uint64(1)
	if content.MIME == clip.PNG {
		kind = 2
	}
	args := [3]uint64{uint64(app.AppContext()), kind, uint64(array)}
	j.callStaticVoid(j.env, cls, method, &args[0])
	if j.exception(j.env) != 0 {
		return errors.New("Android clipboard write failed")
	}
	return nil
}
