//go:build !darwin

package app

func newKeyboardCapture() *keyboardCapture { return &keyboardCapture{} }
