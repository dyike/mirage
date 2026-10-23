//go:build android && cgo

#include "vault_android.h"
#include <jni.h>
#include <string.h>

// Every operation stays on one JNI thread and releases its local references,
// including exceptional paths. No Java classes or generated jars are needed.
typedef struct {
    JavaVM *vm;
    JNIEnv *env;
    int attached, frame;
} VaultJNI;

static const char *begin(VaultJNI *j, uintptr_t vm) {
    if (!vm) return "Android runtime is unavailable";
    j->vm = (JavaVM *)vm;
    jint status = (*j->vm)->GetEnv(j->vm, (void **)&j->env, JNI_VERSION_1_6);
    if (status == JNI_EDETACHED) {
        if ((*j->vm)->AttachCurrentThread(j->vm, &j->env, NULL) != JNI_OK)
            return "could not attach to Android runtime";
        j->attached = 1;
    } else if (status != JNI_OK) {
        return "could not access Android runtime";
    }
    if ((*j->env)->PushLocalFrame(j->env, 96) < 0)
        return "could not allocate Android references";
    j->frame = 1;
    return NULL;
}

static void finish(VaultJNI *j) {
    if (j->env) {
        // Errors are reported to Go without logging credentials or exceptions.
        if ((*j->env)->ExceptionCheck(j->env)) (*j->env)->ExceptionClear(j->env);
        if (j->frame) (*j->env)->PopLocalFrame(j->env, NULL);
    }
    if (j->attached) (*j->vm)->DetachCurrentThread(j->vm);
}

#define CHECK(stage) do { if ((*env)->ExceptionCheck(env)) { result.error = stage; goto done; } } while (0)
#define REQUIRE(value, stage) do { CHECK(stage); if (!(value)) { result.error = stage; goto done; } } while (0)
#define CLASS(var, name) jclass var = (*env)->FindClass(env, name); REQUIRE(var, "could not load " name)
#define METHOD(var, cls, name, sig) jmethodID var = (*env)->GetMethodID(env, cls, name, sig); REQUIRE(var, "could not find " name)
#define STATIC_METHOD(var, cls, name, sig) jmethodID var = (*env)->GetStaticMethodID(env, cls, name, sig); REQUIRE(var, "could not find " name)
#define STRING(var, value) jstring var = (*env)->NewStringUTF(env, value); REQUIRE(var, "could not allocate a string")

static jbyteArray bytes(JNIEnv *env, const void *data, int size) {
    jbyteArray array = (*env)->NewByteArray(env, size);
    if (array && size) (*env)->SetByteArrayRegion(env, array, 0, size, data);
    return array;
}

static void clear_bytes(JNIEnv *env, jbyteArray array) {
    if (!array) return;
    jsize size = (*env)->GetArrayLength(env, array);
    const jbyte zeros[256] = {0};
    for (jsize offset = 0; offset < size; offset += sizeof(zeros)) {
        jsize remaining = size - offset;
        (*env)->SetByteArrayRegion(env, array, offset,
            remaining < sizeof(zeros) ? remaining : sizeof(zeros), zeros);
    }
}

MirageVaultResult mirage_vault_directory(uintptr_t vm, uintptr_t context) {
    MirageVaultResult result = {0};
    VaultJNI j = {0};
    result.error = begin(&j, vm);
    if (result.error) { finish(&j); return result; }
    JNIEnv *env = j.env;
    if (!context) { result.error = "application context is unavailable"; goto done; }
    CLASS(ctx, "android/content/Context");
    METHOD(getDir, ctx, "getNoBackupFilesDir", "()Ljava/io/File;");
    jobject dir = (*env)->CallObjectMethod(env, (jobject)context, getDir);
    REQUIRE(dir, "could not open private storage");
    CLASS(file, "java/io/File");
    METHOD(getPath, file, "getAbsolutePath", "()Ljava/lang/String;");
    jstring path = (*env)->CallObjectMethod(env, dir, getPath);
    REQUIRE(path, "could not resolve private storage");
    const char *str = (*env)->GetStringUTFChars(env, path, NULL);
    REQUIRE(str, "could not read private storage path");
    result.size = (int)strlen(str);
    result.data = malloc(result.size);
    if (result.data) memcpy(result.data, str, result.size);
    else result.error = "out of memory";
    (*env)->ReleaseStringUTFChars(env, path, str);
done:
    finish(&j);
    return result;
}

MirageVaultResult mirage_vault_crypt(uintptr_t vm, int encrypt,
        const void *id, int id_size, const void *data, int size) {
    MirageVaultResult result = {0};
    // Format: version (1), random GCM nonce (12), ciphertext + tag (16).
    if (!encrypt && (size < 29 || ((const unsigned char *)data)[0] != 1)) {
        result.error = "invalid saved password";
        return result;
    }
    VaultJNI j = {0};
    result.error = begin(&j, vm);
    if (result.error) { finish(&j); return result; }
    JNIEnv *env = j.env;
    jbyteArray plain = NULL;
    CLASS(storeClass, "java/security/KeyStore");
    STATIC_METHOD(getStore, storeClass, "getInstance", "(Ljava/lang/String;)Ljava/security/KeyStore;");
    STRING(provider, "AndroidKeyStore");
    STRING(alias, "com.dyike.mirage.passwords.v1");
    jobject store = (*env)->CallStaticObjectMethod(env, storeClass, getStore, provider);
    REQUIRE(store, "could not open Android Keystore");
    METHOD(load, storeClass, "load", "(Ljava/security/KeyStore$LoadStoreParameter;)V");
    (*env)->CallVoidMethod(env, store, load, NULL);
    CHECK("could not load Android Keystore");
    METHOD(getKey, storeClass, "getKey", "(Ljava/lang/String;[C)Ljava/security/Key;");
    jobject key = (*env)->CallObjectMethod(env, store, getKey, alias, NULL);
    CHECK("could not read encryption key");
    if (!key && !encrypt) { result.error = "saved password key is unavailable; enter the password again"; goto done; }
    if (!key) {
        CLASS(builderClass, "android/security/keystore/KeyGenParameterSpec$Builder");
        METHOD(ctor, builderClass, "<init>", "(Ljava/lang/String;I)V");
        // KeyProperties.PURPOSE_ENCRYPT | PURPOSE_DECRYPT.
        jobject builder = (*env)->NewObject(env, builderClass, ctor, alias, (jint)3);
        REQUIRE(builder, "could not configure encryption key");
        CLASS(stringClass, "java/lang/String");
        STRING(gcm, "GCM");
        STRING(noPadding, "NoPadding");
        jobjectArray modes = (*env)->NewObjectArray(env, 1, stringClass, gcm);
        REQUIRE(modes, "could not configure GCM");
        jobjectArray paddings = (*env)->NewObjectArray(env, 1, stringClass, noPadding);
        REQUIRE(paddings, "could not configure padding");
        METHOD(setModes, builderClass, "setBlockModes", "([Ljava/lang/String;)Landroid/security/keystore/KeyGenParameterSpec$Builder;");
        (*env)->CallObjectMethod(env, builder, setModes, modes);
        CHECK("could not configure GCM");
        METHOD(setPaddings, builderClass, "setEncryptionPaddings", "([Ljava/lang/String;)Landroid/security/keystore/KeyGenParameterSpec$Builder;");
        (*env)->CallObjectMethod(env, builder, setPaddings, paddings);
        CHECK("could not configure padding");
        METHOD(setSize, builderClass, "setKeySize", "(I)Landroid/security/keystore/KeyGenParameterSpec$Builder;");
        (*env)->CallObjectMethod(env, builder, setSize, (jint)256);
        CHECK("could not configure AES-256");
        METHOD(build, builderClass, "build", "()Landroid/security/keystore/KeyGenParameterSpec;");
        jobject spec = (*env)->CallObjectMethod(env, builder, build);
        REQUIRE(spec, "could not build encryption parameters");
        CLASS(generatorClass, "javax/crypto/KeyGenerator");
        STATIC_METHOD(getGenerator, generatorClass, "getInstance", "(Ljava/lang/String;Ljava/lang/String;)Ljavax/crypto/KeyGenerator;");
        STRING(aes, "AES");
        jobject generator = (*env)->CallStaticObjectMethod(env, generatorClass, getGenerator, aes, provider);
        REQUIRE(generator, "could not open AES key generator");
        METHOD(initGenerator, generatorClass, "init", "(Ljava/security/spec/AlgorithmParameterSpec;)V");
        (*env)->CallVoidMethod(env, generator, initGenerator, spec);
        CHECK("could not initialize AES key generator");
        METHOD(generate, generatorClass, "generateKey", "()Ljavax/crypto/SecretKey;");
        key = (*env)->CallObjectMethod(env, generator, generate);
        REQUIRE(key, "could not create encryption key");
    }
    CLASS(cipherClass, "javax/crypto/Cipher");
    STATIC_METHOD(getCipher, cipherClass, "getInstance", "(Ljava/lang/String;)Ljavax/crypto/Cipher;");
    STRING(transform, "AES/GCM/NoPadding");
    jobject cipher = (*env)->CallStaticObjectMethod(env, cipherClass, getCipher, transform);
    REQUIRE(cipher, "could not create password cipher");
    if (encrypt) {
        METHOD(init, cipherClass, "init", "(ILjava/security/Key;)V");
        // Let the Keystore generate a fresh random nonce for every write.
        (*env)->CallVoidMethod(env, cipher, init, (jint)1, key);
        CHECK("could not initialize password encryption");
    } else {
        CLASS(gcmClass, "javax/crypto/spec/GCMParameterSpec");
        METHOD(ctor, gcmClass, "<init>", "(I[B)V");
        jbyteArray iv = bytes(env, (const char *)data+1, 12);
        REQUIRE(iv, "could not read saved nonce");
        jobject spec = (*env)->NewObject(env, gcmClass, ctor, (jint)128, iv);
        REQUIRE(spec, "could not configure password decryption");
        METHOD(init, cipherClass, "init", "(ILjava/security/Key;Ljava/security/spec/AlgorithmParameterSpec;)V");
        (*env)->CallVoidMethod(env, cipher, init, (jint)2, key, spec);
        CHECK("could not initialize password decryption");
    }
    // Bind each ciphertext to its connection so files cannot be swapped.
    METHOD(updateAAD, cipherClass, "updateAAD", "([B)V");
    jbyteArray account = bytes(env, id, id_size);
    REQUIRE(account, "could not read connection identifier");
    (*env)->CallVoidMethod(env, cipher, updateAAD, account);
    CHECK("could not authenticate connection identifier");
    jbyteArray input = bytes(env, encrypt ? data : (const char *)data+13, encrypt ? size : size-13);
    if (encrypt) plain = input;
    REQUIRE(input, "could not read password data");
    METHOD(doFinal, cipherClass, "doFinal", "([B)[B");
    jbyteArray output = (*env)->CallObjectMethod(env, cipher, doFinal, input);
    if (!encrypt) plain = output;
    REQUIRE(output, "password encryption or authentication failed; enter the password again");
    int outputSize = (*env)->GetArrayLength(env, output);
    result.size = outputSize + (encrypt ? 13 : 0);
    result.data = malloc(result.size ? result.size : 1);
    if (!result.data) { result.error = "out of memory"; goto done; }
    if (encrypt) {
        METHOD(getIV, cipherClass, "getIV", "()[B");
        jbyteArray iv = (*env)->CallObjectMethod(env, cipher, getIV);
        REQUIRE(iv, "could not read encryption nonce");
        if ((*env)->GetArrayLength(env, iv) != 12) { result.error = "invalid encryption nonce"; goto done; }
        ((char *)result.data)[0] = 1;
        (*env)->GetByteArrayRegion(env, iv, 0, 12, (jbyte *)result.data+1);
        CHECK("could not copy encryption nonce");
    }
    (*env)->GetByteArrayRegion(env, output, 0, outputSize, (jbyte *)result.data+(encrypt ? 13 : 0));
    CHECK("could not copy password result");
done:
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    clear_bytes(env, plain);
    finish(&j);
    return result;
}

void mirage_vault_free(MirageVaultResult result) {
    if (result.data) {
        volatile unsigned char *p = result.data;
        for (int i = 0; i < result.size; i++) p[i] = 0;
        free(result.data);
    }
}
