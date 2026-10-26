package credentials

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Credentials are protected by Windows Credential Manager for the current
// user. Connection JSON never contains passwords, and an empty password is
// distinct from a missing credential.
type systemVault struct{}

func New() Vault { return systemVault{} }

var (
	credentialDLL = windows.NewLazySystemDLL("advapi32.dll")
	credRead      = credentialDLL.NewProc("CredReadW")
	credWrite     = credentialDLL.NewProc("CredWriteW")
	credDelete    = credentialDLL.NewProc("CredDeleteW")
	credFree      = credentialDLL.NewProc("CredFree")
)

// CREDENTIALW from wincred.h. Pointer fields retain the native alignment on
// both 32-bit and 64-bit Windows.
type winCredential struct {
	Flags, Type             uint32
	TargetName, Comment     *uint16
	LastWritten             windows.Filetime
	BlobSize                uint32
	Blob                    *byte
	Persist, AttributeCount uint32
	Attributes              uintptr
	TargetAlias, UserName   *uint16
}

func credentialTarget(id string) *uint16 {
	return windows.StringToUTF16Ptr(fmt.Sprintf("com.dyike.mirage/%x", sha256.Sum256([]byte(id))))
}

func (systemVault) Get(id string) (string, error) {
	var credential *winCredential
	r, _, err := credRead.Call(uintptr(unsafe.Pointer(credentialTarget(id))), 1, 0, uintptr(unsafe.Pointer(&credential)))
	if r == 0 {
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			return "", os.ErrNotExist
		}
		return "", fmt.Errorf("couldn't read password from Windows Credential Manager: %w", err)
	}
	defer credFree.Call(uintptr(unsafe.Pointer(credential)))
	if credential.BlobSize > 5120 || credential.Blob == nil && credential.BlobSize != 0 {
		return "", errors.New("invalid Windows credential")
	}
	return string(unsafe.Slice(credential.Blob, credential.BlobSize)), nil
}

func (systemVault) Set(id, password string) error {
	data := []byte(password)
	defer clear(data)
	if len(data) > 5120 {
		return errors.New("password exceeds Windows Credential Manager's 5120-byte limit")
	}
	c := winCredential{Type: 1, TargetName: credentialTarget(id), Persist: 2, BlobSize: uint32(len(data))}
	if len(data) > 0 {
		c.Blob = &data[0]
	}
	r, _, err := credWrite.Call(uintptr(unsafe.Pointer(&c)), 0)
	runtime.KeepAlive(data)
	if r == 0 {
		return fmt.Errorf("couldn't save password in Windows Credential Manager: %w", err)
	}
	return nil
}

func (systemVault) Delete(id string) error {
	r, _, err := credDelete.Call(uintptr(unsafe.Pointer(credentialTarget(id))), 1, 0)
	if r == 0 && !errors.Is(err, windows.ERROR_NOT_FOUND) {
		return fmt.Errorf("couldn't remove password from Windows Credential Manager: %w", err)
	}
	return nil
}
