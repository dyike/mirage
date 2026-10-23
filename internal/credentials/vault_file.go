package credentials

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// encryptedVault stores only authenticated ciphertext. The platform owns the
// non-exportable key and supplies a private, non-backed-up directory.
type encryptedVault struct {
	mu        sync.Mutex
	directory func() (string, error)
	crypt     func(encrypt bool, id string, data []byte) ([]byte, error)
}

func (v *encryptedVault) path(id string) (string, error) {
	dir, err := v.directory()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, fmt.Sprintf("%x.credential", sha256.Sum256([]byte(id)))), nil
}

func (v *encryptedVault) Get(id string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	path, err := v.path(id)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	plain, err := v.crypt(false, id, data)
	if err != nil {
		return "", err
	}
	defer clear(plain)
	return string(plain), nil
}

func (v *encryptedVault) Set(id, password string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	path, err := v.path(id)
	if err != nil {
		return err
	}
	plain := []byte(password)
	defer clear(plain)
	data, err := v.crypt(true, id, plain)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".credential-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (v *encryptedVault) Delete(id string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	path, err := v.path(id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
