package mirage

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"
	"sync"
)

//go:embed assets/icons/app.png
var appIconPNG []byte

// AppIcon returns the shared application artwork, embedded on every platform.
// Callers must treat the returned pixels as read-only.
var AppIcon = sync.OnceValue(func() image.Image {
	img, err := png.Decode(bytes.NewReader(appIconPNG))
	if err != nil {
		panic("decode embedded Mirage icon: " + err.Error())
	}
	return img
})
