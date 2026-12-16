//go:build !android && !ios

package nativefield

func present([]byte) {}
func dismissPlatform() {}
