//go:build darwin || ios

package terminalemoji

import (
	"image"
	"testing"
)

func TestRenderAppleColorEmoji(t *testing.T) {
	for _, cluster := range []string{"😀", "🚀", "🇨🇳", "👨‍💻"} {
		img := Render(cluster, 32, 40, 40)
		rgba, ok := img.(*image.RGBA)
		if !ok || rgba == nil {
			t.Fatalf("Render(%q) returned %T, want *image.RGBA", cluster, img)
		}
		nonZero := 0
		for i := 3; i < len(rgba.Pix); i += 4 {
			if rgba.Pix[i] > 0 {
				nonZero++
			}
		}
		if nonZero < 50 {
			t.Fatalf("Render(%q) drew only %d non-transparent pixels", cluster, nonZero)
		}
	}
}
