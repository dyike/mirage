package terminalemoji

/*
#include <jni.h>
#include <stdlib.h>
static unsigned char *renderEmoji(JavaVM *vm, jobject context, const jchar *text, int length, int size, int width, int height, int *count) {
 JNIEnv *env = NULL;
 int attached = 0;
 unsigned char *result = NULL;
 if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) == JNI_EDETACHED) {
  if ((*vm)->AttachCurrentThread(vm, &env, NULL) != JNI_OK) return NULL;
  attached = 1;
 }
 if (!env) return NULL;
 if ((*env)->PushLocalFrame(env, 16) < 0) goto done;
 jclass contextClass = (*env)->GetObjectClass(env, context);
 jmethodID getLoader = (*env)->GetMethodID(env, contextClass, "getClassLoader", "()Ljava/lang/ClassLoader;");
 if (!getLoader) goto pop;
 jobject loader = (*env)->CallObjectMethod(env, context, getLoader);
 if (!loader || (*env)->ExceptionCheck(env)) goto pop;
 jclass loaderClass = (*env)->GetObjectClass(env, loader);
 jmethodID load = (*env)->GetMethodID(env, loaderClass, "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;");
 if (!load) goto pop;
 jstring name = (*env)->NewStringUTF(env, "com.dyike.mirage.TerminalEmoji");
 if (!name) goto pop;
 jclass cls = (*env)->CallObjectMethod(env, loader, load, name);
 if (!cls || (*env)->ExceptionCheck(env)) goto pop;
 jmethodID render = (*env)->GetStaticMethodID(env, cls, "render", "(Ljava/lang/String;III)[B");
 if (!render) goto pop;
 jstring str = (*env)->NewString(env, text, length);
 if (!str) goto pop;
 jbyteArray data = (*env)->CallStaticObjectMethod(env, cls, render, str, size, width, height);
 if (!data || (*env)->ExceptionCheck(env)) goto pop;
 *count = (*env)->GetArrayLength(env, data);
 if (*count <= 0 || *count > 4*1024*1024) goto pop;
 result = malloc(*count);
 if (result) (*env)->GetByteArrayRegion(env, data, 0, *count, (jbyte *)result);
 if ((*env)->ExceptionCheck(env)) { free(result); result = NULL; }
 pop:
 (*env)->PopLocalFrame(env, NULL);
 done:
 if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
 if (attached) (*vm)->DetachCurrentThread(vm);
 return result;
}
*/
import "C"

import (
	"bytes"
	"github.com/dyike/keel/gio/app"
	"image"
	"image/png"
	"runtime"
	"unicode/utf16"
	"unsafe"
)

func Render(text string, size, width, height int) image.Image {
	units := utf16.Encode([]rune(text))
	vm := app.JavaVM()
	if vm == 0 || app.AppContext() == 0 || len(units) == 0 || len(units) > 128 {
		return nil
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var count C.int
	data := C.renderEmoji((*C.JavaVM)(unsafe.Pointer(vm)), C.jobject(unsafe.Pointer(app.AppContext())), (*C.jchar)(unsafe.Pointer(&units[0])), C.int(len(units)), C.int(size), C.int(width), C.int(height), &count)
	if data == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(data))
	img, _ := png.Decode(bytes.NewReader(C.GoBytes(unsafe.Pointer(data), count)))
	return img
}
