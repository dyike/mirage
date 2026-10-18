package credentials

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

var keychain struct {
	once                         sync.Once
	err                          error
	keys                         map[string]uintptr
	release                      func(uintptr)
	stringCreate                 func(uintptr, *byte, int, uint32, bool) uintptr
	dictionaryCreate             func(uintptr, *uintptr, *uintptr, int, uintptr, uintptr) uintptr
	dataCreate                   func(uintptr, *byte, int) uintptr
	dataLength                   func(uintptr) int
	dataBytes                    func(uintptr) unsafe.Pointer
	copyMatching                 func(uintptr, *uintptr) int32
	add                          func(uintptr, *uintptr) int32
	update                       func(uintptr, uintptr) int32
	delete                       func(uintptr) int32
	keyCallbacks, valueCallbacks uintptr
}

type systemVault struct{}

func New() Vault { return systemVault{} }

func loadKeychain() error {
	keychain.once.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			keychain.err = err
			return
		}
		security, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			keychain.err = err
			return
		}
		purego.RegisterLibFunc(&keychain.release, cf, "CFRelease")
		purego.RegisterLibFunc(&keychain.stringCreate, cf, "CFStringCreateWithBytes")
		purego.RegisterLibFunc(&keychain.dictionaryCreate, cf, "CFDictionaryCreate")
		purego.RegisterLibFunc(&keychain.dataCreate, cf, "CFDataCreate")
		purego.RegisterLibFunc(&keychain.dataLength, cf, "CFDataGetLength")
		purego.RegisterLibFunc(&keychain.dataBytes, cf, "CFDataGetBytePtr")
		purego.RegisterLibFunc(&keychain.copyMatching, security, "SecItemCopyMatching")
		purego.RegisterLibFunc(&keychain.add, security, "SecItemAdd")
		purego.RegisterLibFunc(&keychain.update, security, "SecItemUpdate")
		purego.RegisterLibFunc(&keychain.delete, security, "SecItemDelete")
		keychain.keyCallbacks, err = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks")
		if err != nil {
			keychain.err = err
			return
		}
		keychain.valueCallbacks, err = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks")
		if err != nil {
			keychain.err = err
			return
		}
		keychain.keys = map[string]uintptr{}
		for _, name := range []string{"kSecClass", "kSecClassGenericPassword", "kSecAttrService", "kSecAttrAccount", "kSecValueData", "kSecReturnData", "kSecMatchLimit", "kSecMatchLimitOne", "kSecAttrAccessible", "kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly"} {
			address, err := purego.Dlsym(security, name)
			if err != nil {
				keychain.err = err
				return
			}
			keychain.keys[name] = **(**uintptr)(unsafe.Pointer(&address))
		}
		address, err := purego.Dlsym(cf, "kCFBooleanTrue")
		if err != nil {
			keychain.err = err
			return
		}
		keychain.keys["true"] = **(**uintptr)(unsafe.Pointer(&address))
	})
	return keychain.err
}

func keychainString(value string) uintptr {
	bytes := []byte(value)
	return keychain.stringCreate(0, unsafe.SliceData(bytes), len(bytes), 0x08000100, false)
}

func keychainDictionary(values map[string]uintptr) uintptr {
	keys, objects := make([]uintptr, 0, len(values)), make([]uintptr, 0, len(values))
	for name, value := range values {
		keys = append(keys, keychain.keys[name])
		objects = append(objects, value)
	}
	return keychain.dictionaryCreate(0, unsafe.SliceData(keys), unsafe.SliceData(objects), len(keys), keychain.keyCallbacks, keychain.valueCallbacks)
}

func keychainQuery(id string) (map[string]uintptr, func()) {
	service, account := keychainString("com.dyike.mirage"), keychainString(id)
	return map[string]uintptr{"kSecClass": keychain.keys["kSecClassGenericPassword"], "kSecAttrService": service, "kSecAttrAccount": account}, func() { keychain.release(service); keychain.release(account) }
}

func (systemVault) Get(id string) (string, error) {
	if err := loadKeychain(); err != nil {
		return "", err
	}
	values, release := keychainQuery(id)
	defer release()
	values["kSecReturnData"], values["kSecMatchLimit"] = keychain.keys["true"], keychain.keys["kSecMatchLimitOne"]
	query := keychainDictionary(values)
	defer keychain.release(query)
	var data uintptr
	status := keychain.copyMatching(query, &data)
	if status != 0 {
		return "", fmt.Errorf("couldn't read password from Keychain (%d)", status)
	}
	defer keychain.release(data)
	return string(unsafe.Slice((*byte)(keychain.dataBytes(data)), keychain.dataLength(data))), nil
}

func (systemVault) Set(id, password string) error {
	if err := loadKeychain(); err != nil {
		return err
	}
	values, release := keychainQuery(id)
	defer release()
	query := keychainDictionary(values)
	defer keychain.release(query)
	bytes := []byte(password)
	data := keychain.dataCreate(0, unsafe.SliceData(bytes), len(bytes))
	defer keychain.release(data)
	attributes := map[string]uintptr{"kSecValueData": data, "kSecAttrAccessible": keychain.keys["kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly"]}
	update := keychainDictionary(attributes)
	defer keychain.release(update)
	status := keychain.update(query, update)
	if status == -25300 {
		for name, value := range attributes {
			values[name] = value
		}
		item := keychainDictionary(values)
		defer keychain.release(item)
		status = keychain.add(item, nil)
	}
	if status != 0 {
		return fmt.Errorf("couldn't save password in Keychain (%d)", status)
	}
	return nil
}

func (systemVault) Delete(id string) error {
	if err := loadKeychain(); err != nil {
		return err
	}
	values, release := keychainQuery(id)
	defer release()
	query := keychainDictionary(values)
	defer keychain.release(query)
	if status := keychain.delete(query); status != 0 && status != -25300 {
		return fmt.Errorf("couldn't remove password from Keychain (%d)", status)
	}
	return nil
}
