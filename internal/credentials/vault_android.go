package credentials

/*
#include "vault_android.h"
*/
import "C"

import (
	"errors"
	"path/filepath"
	"sync"
	"unsafe"

	"github.com/dyike/keel/gio/app"
)

// Multiple vault handles must not race to generate and replace the shared key.
var androidKeyMu sync.Mutex

// AndroidKeyStore keeps the AES key in the OS. Files hold only GCM ciphertext
// in Context.getNoBackupFilesDir(), so device restore cannot orphan a copied
// password from its device-bound key. All APIs are available since API 23.
func New() Vault {
	return &encryptedVault{
		directory: func() (string, error) {
			result := C.mirage_vault_directory(C.uintptr_t(app.JavaVM()), C.uintptr_t(app.AppContext()))
			data, err := androidVaultResult(result)
			if err != nil {
				return "", err
			}
			return filepath.Join(string(data), "mirage-credentials"), nil
		},
		crypt: func(encrypt bool, id string, data []byte) ([]byte, error) {
			androidKeyMu.Lock()
			defer androidKeyMu.Unlock()
			mode := C.int(0)
			if encrypt {
				mode = 1
			}
			account := []byte(id)
			return androidVaultResult(C.mirage_vault_crypt(C.uintptr_t(app.JavaVM()), mode,
				unsafe.Pointer(unsafe.SliceData(account)), C.int(len(account)),
				unsafe.Pointer(unsafe.SliceData(data)), C.int(len(data))))
		},
	}
}

func androidVaultResult(result C.MirageVaultResult) ([]byte, error) {
	defer C.mirage_vault_free(result)
	if result.error != nil {
		return nil, errors.New("Android secure password storage: " + C.GoString(result.error))
	}
	return C.GoBytes(result.data, result.size), nil
}
