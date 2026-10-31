//go:build !darwin && !windows

package app

func newKeyboardCapture() *keyboardCapture { return &keyboardCapture{} }
