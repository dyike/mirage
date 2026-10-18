//go:build !darwin || ios

package app

func newKeyboardCapture() *keyboardCapture { return &keyboardCapture{} }
