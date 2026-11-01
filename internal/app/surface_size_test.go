package app

import (
	"image"
	"math"
	"testing"
)

func TestIOSSurfacePixelsAfterKeyboardDismissal(t *testing.T) {
	for _, tt := range []struct {
		width, height, scale float64
		want                 image.Point
	}{
		{1194, 350, 2, image.Pt(2388, 700)},
		{1194, 834, 2, image.Pt(2388, 1668)},
		{834, 1194, 2, image.Pt(1668, 2388)},
		{600.25, 400.75, 2, image.Pt(1201, 802)},
		{0, 834, 2, image.Point{}},
		{1194, -10, 2, image.Point{}},
		{1194, 834, 0, image.Point{}},
		{math.NaN(), 834, 2, image.Point{}},
	} {
		if got := iosSurfacePixels(tt.width, tt.height, tt.scale); got != tt.want {
			t.Fatalf("surface %gx%g @%g: got %v, want %v", tt.width, tt.height, tt.scale, got, tt.want)
		}
	}
}
