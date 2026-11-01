package app

import (
	"image"
	"math"
)

// Match Gio's point-to-pixel rounding for both its viewport and Metal drawable.
func iosSurfacePixels(width, height, scale float64) image.Point {
	w, h := width*scale, height*scale
	if w <= 0 || h <= 0 || math.IsNaN(w) || math.IsNaN(h) || math.IsInf(w, 0) || math.IsInf(h, 0) {
		return image.Point{}
	}
	return image.Pt(int(w+.5), int(h+.5))
}
