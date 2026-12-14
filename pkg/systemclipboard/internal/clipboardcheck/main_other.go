//go:build !android

package main

// Keel resolves the entry point on the build host before cross-compiling.
func main() { panic("clipboardcheck runs only inside an Android APK") }
