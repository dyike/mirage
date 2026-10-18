package app

import (
	"os"
	"testing"

	"github.com/dyike/keel/gio/font/opentype"
)

// A font can expose character mappings but no usable outlines, as the iOS
// system font did. Check both with the renderer's own parser.
func TestIOSFontHasChineseOutlines(t *testing.T) {
	data, err := os.ReadFile("fonts/NotoSansCJKsc-Regular.otf")
	if err != nil {
		t.Fatal(err)
	}
	fonts, err := opentype.ParseCollection(data)
	if err != nil {
		t.Fatal(err)
	}
	face := fonts[0].Face.Face()
	for _, r := range "中文测试机器连接用户名密码远程桌面简体繁體輸入法abc123" {
		glyph, ok := face.NominalGlyph(r)
		if !ok || glyph == 0 {
			t.Errorf("missing character %q", r)
			continue
		}
		outline, ok := face.GlyphDataOutline(glyph)
		if !ok || len(outline.Segments) == 0 {
			t.Errorf("missing drawable outline for %q", r)
		}
	}
}
