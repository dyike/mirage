//go:build !windows

package app

func initialWindowSize(width, height int) (int, int) {
	return width, height
}
