//go:build !darwin

package credentials

func New() Vault { return nil }
