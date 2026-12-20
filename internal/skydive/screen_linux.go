//go:build !android

package skydive

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"

	"golang.org/x/image/draw"
)

// Only the current remote view is sampled. Never use a host screenshot or
// write a frame to disk. Bound large Retina frames before encoding.
func encodeFrame(img image.Image) ([]byte, error) {
	if img == nil || img.Bounds().Empty() {
		return nil, errors.New("无法读取远程画面")
	}
	b := img.Bounds()
	if edge := max(b.Dx(), b.Dy()); edge > 1920 {
		dst := image.NewRGBA(image.Rect(0, 0, max(1, b.Dx()*1920/edge), max(1, b.Dy()*1920/edge)))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img = dst
	}
	var buf bytes.Buffer
	buf.WriteByte(2)
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
