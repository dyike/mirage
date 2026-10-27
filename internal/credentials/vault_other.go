//go:build !darwin && !android && !windows

package credentials

func New() Vault { return nil }
