package ui

import "image"

// NSEvent mouse kinds used by the macOS titlebar bridge.
const (
	titlebarMouseDown = 1
	titlebarMouseUp   = 2
	titlebarMouseDrag = 6
)

type titlebarControlRect struct {
	left, top, right, bottom float64
}

type titlebarControlRegions [2]titlebarControlRect

func titlebarControls(navigation, tools image.Rectangle, scale float32) titlebarControlRegions {
	if scale <= 0 {
		scale = 1
	}
	var regions titlebarControlRegions
	for i, r := range [2]image.Rectangle{navigation, tools} {
		regions[i] = titlebarControlRect{float64(r.Min.X) / float64(scale), float64(r.Min.Y) / float64(scale),
			float64(r.Max.X) / float64(scale), float64(r.Max.Y) / float64(scale)}
	}
	return regions
}

func (regions titlebarControlRegions) contains(x, y float64) bool {
	for _, r := range regions {
		if x >= r.left && x < r.right && y >= r.top && y < r.bottom {
			return true
		}
	}
	return false
}

// A release/drag belongs to the view that received the press, even if the
// pointer left the button or its geometry changed during that gesture.
type titlebarMouseCapture struct{ view uintptr }

func (c *titlebarMouseCapture) target(kind int, view uintptr, overControl bool) uintptr {
	switch kind {
	case titlebarMouseDown:
		c.view = 0
		if overControl {
			c.view = view
		}
		return c.view
	case titlebarMouseUp:
		target := c.view
		c.view = 0
		if target == view {
			return target
		}
	case titlebarMouseDrag:
		if c.view == view {
			return c.view
		}
	}
	return 0
}
