//go:build !android && !ios

// Package mobilebackground bounds how long a remote session survives an app switch.
package mobilebackground

func SetActive(bool) error { return nil }

func State() (background, expired bool) { return false, false }

func SetOnChange(func(background, expired bool)) {}

func ConfigurePictureInPicture(int, int) {}

func EnterPictureInPicture(int, int) bool { return false }

func StopPictureInPicture() {}

func InPictureInPicture() bool { return false }

func PushPictureInPictureBuffer(uintptr) {}

func PushPictureInPictureRGBA([]byte, int, int, int) {}

func SetAutoPictureInPicture(bool) {}
