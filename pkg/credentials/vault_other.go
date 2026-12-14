//go:build !darwin && !android && !windows && !linux

package credentials

func New() Vault { return nil }
