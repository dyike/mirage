//go:build !android && !ios

// Package mobilebackground bounds how long a remote session survives an app switch.
package mobilebackground

func SetActive(bool) error { return nil }

func State() (background, expired bool) { return false, false }
