//go:build !darwin && !android

package credentials

func New() Vault { return nil }
