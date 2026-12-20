//go:build (linux && !android && arm64) || (darwin && !ios && amd64)

package video

func configureDownload(uintptr) {}
