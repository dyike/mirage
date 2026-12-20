package nativefield

/*
#include <jni.h>
#include <stdint.h>
#include <stdlib.h>
extern void fieldEdit(int token, void *data, int length, int submit);
extern void platformFocus(int token,int active);
static void focus(JNIEnv *env,jclass cls,jint token,jboolean active){platformFocus(token,active);}
static void edit(JNIEnv *env,jclass cls,jint token,jbyteArray data,jboolean submit){
 jsize n=(*env)->GetArrayLength(env,data);
 jbyte *p=(*env)->GetByteArrayElements(env,data,NULL);
 if(!p)return;
 fieldEdit(token,p,n,submit);
 (*env)->ReleaseByteArrayElements(env,data,p,JNI_ABORT);
}

static void update(uintptr_t vmPtr,uintptr_t ctx,void *bytes,int size){
 JavaVM *vm=(JavaVM*)vmPtr;
 JNIEnv *env=NULL;
 int attached=(*vm)->GetEnv(vm,(void**)&env,JNI_VERSION_1_6)==JNI_EDETACHED;
 if(attached && (*vm)->AttachCurrentThread(vm,&env,NULL)!=JNI_OK)return;
 if((*env)->PushLocalFrame(env,12)<0)goto end;
 static jclass cls;
 static jmethodID show;
 if(!cls){
  jobject context=(jobject)ctx;
  jclass c=(*env)->GetObjectClass(env,context);
  jmethodID get=(*env)->GetMethodID(env,c,"getClassLoader","()Ljava/lang/ClassLoader;");
  jobject loader=(*env)->CallObjectMethod(env,context,get);
  jmethodID load=(*env)->GetMethodID(env,(*env)->GetObjectClass(env,loader),"loadClass","(Ljava/lang/String;)Ljava/lang/Class;");
  jstring name=(*env)->NewStringUTF(env,"com.dyike.mirage.NativeFields");
  jclass local=(jclass)(*env)->CallObjectMethod(env,loader,load,name);
  if(!local || (*env)->ExceptionCheck(env))goto pop;
  JNINativeMethod methods[]={{"edit","(I[BZ)V",(void*)edit},{"focus","(IZ)V",(void*)focus}};
  if((*env)->RegisterNatives(env,local,methods,2)!=JNI_OK)goto pop;
  show=(*env)->GetStaticMethodID(env,local,"update","([B)V");
  if(!show)goto pop;
  cls=(*env)->NewGlobalRef(env,local);
 }
 jbyteArray data=(*env)->NewByteArray(env,size);
 if(!data)goto pop;
 (*env)->SetByteArrayRegion(env,data,0,size,(const jbyte*)bytes);
 (*env)->CallStaticVoidMethod(env,cls,show,data);
 pop:
 (*env)->PopLocalFrame(env,NULL);
 end:
 if((*env)->ExceptionCheck(env)){(*env)->ExceptionDescribe(env);(*env)->ExceptionClear(env);}
 if(attached)(*vm)->DetachCurrentThread(vm);
}
*/
import "C"
import (
	"encoding/json"
	"github.com/dyike/keel/gio/app"
	"unsafe"
)

func presentFields(snapshot []field) {
	if data, err := json.Marshal(snapshot); err == nil {
		present(data)
	}
}

func present(data []byte) {
	C.update(C.uintptr_t(app.JavaVM()), C.uintptr_t(app.AppContext()), unsafe.Pointer(&data[0]), C.int(len(data)))
}

//export fieldEdit
func fieldEdit(token C.int, data unsafe.Pointer, length C.int, submit C.int) {
	edited(int(token), C.GoStringN((*C.char)(data), length), submit != 0)
}

//export platformFocus
func platformFocus(token, active C.int) { focusChanged(int(token), active != 0) }

// ShowInputMethodPicker uses the existing Java bridge, without adding JNI calls.
func ShowInputMethodPicker() { present([]byte("input-method-picker")) }

func dismissPlatform() { present([]byte("dismiss")) }
