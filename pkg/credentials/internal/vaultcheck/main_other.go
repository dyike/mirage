//go:build !android

package main

// The packager resolves this package on the host before building for Android.
func main() { panic("vaultcheck must run as an Android APK") }
