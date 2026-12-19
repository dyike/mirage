package app

import (
	"github.com/dyike/keel/gio/font"

	"github.com/dyike/keel/gio/text"
	"golang.org/x/image/math/fixed"
	"os"
	"testing"

	"github.com/dyike/keel/gio/font/opentype"
	"github.com/dyike/keel/ui/theme"
)

func readTestFont(t *testing.T, path string) []byte {
	t.Helper()
	compressed, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := decompressEmbeddedFont(compressed)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A font can expose character mappings but no usable outlines, as the iOS
// system font did. Check both with the renderer's own parser.
func TestIOSFontHasChineseOutlines(t *testing.T) {
	data := readTestFont(t, "fonts/NotoSansCJKsc-Regular.otf.zst")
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

func TestAndroidSystemSymbolAndEmojiGlyphs(t *testing.T) {
	directory := os.Getenv("MIRAGE_TEST_ANDROID_FONT_DIR")
	if directory == "" {
		t.Skip("set MIRAGE_TEST_ANDROID_FONT_DIR to device fonts")
	}
	faces := androidTerminalFallbackFaces(directory)
	names := map[string]bool{}
	for _, face := range faces {
		name := string(face.Font.Typeface)
		if names[name] {
			t.Fatalf("duplicate fallback family %s", name)
		}
		names[name] = true
	}
	for _, r := range "❯➜←↓↑→─│┌┐└┘😀😂🎉🚀👍" {
		found := false
		for _, f := range faces {
			face := f.Face.Face()
			glyph, ok := face.NominalGlyph(r)
			if ok && glyph != 0 && face.GlyphData(glyph) != nil {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no drawable fallback for %c (U+%04X)", r, r)
		}
	}
}

func TestMobileTabIsBlank(t *testing.T) {
	data := readTestFont(t, "fonts/NotoSansCJKsc-Regular.otf.zst")
	faces, err := opentype.ParseCollectionShared(data)
	if err != nil {
		t.Fatal(err)
	}
	sh := mobileShaper(faces)
	for _, family := range []font.Typeface{"Go", "Go Mono", "Noto Sans CJK SC"} {
		for _, value := range []string{"a\tb", "中\t文", "\t", "\t\tx", "x\t"} {
			sh.LayoutString(text.Parameters{Font: font.Font{Typeface: family}, PxPerEm: fixed.I(16), MaxWidth: 1000}, value)
			for _, r := range value {
				g, ok := sh.NextGlyph()
				if r == '\t' && (!ok || g.Runes != 1 || g.Advance <= 0 || !g.Bounds.Empty()) {
					t.Errorf("%s %q tab: %+v", family, value, g)
				}
			}
		}
	}
}

func TestTabShaperDoesNotMutateSharedFont(t *testing.T) {
	data := readTestFont(t, "fonts/NotoSansCJKsc-Regular.otf.zst")
	faces, err := opentype.ParseCollectionShared(data)
	if err != nil {
		t.Fatal(err)
	}
	original := faces[0].Face.Face().Font
	glyph, found := original.Cmap.Lookup('\t')
	_ = tabAwareShaper(faces)
	if after, ok := original.Cmap.Lookup('\t'); after != glyph || ok != found {
		t.Fatal("tab-aware shaper mutated shared font")
	}
	wrapped := theme.TabAwareFaces(faces)
	a, b := wrapped[0].Face.Face(), wrapped[0].Face.Face()
	if a == b || a.Font == b.Font || a.Font == original {
		t.Fatal("shapers share mutable font state")
	}
}

func TestMobileMonoFontOutlines(t *testing.T) {
	for _, path := range []string{"fonts/JetBrainsMonoNerdFont-Regular.ttf.zst", "fonts/JetBrainsMonoNerdFont-Bold.ttf.zst"} {
		data := readTestFont(t, path)
		faces, err := opentype.ParseCollectionShared(data)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		face := faces[0].Face.Face()
		for _, r := range "abcXYZ0123{}[]()─│┌┐└┘❯➜\ue0b0\uf113" {
			glyph, ok := face.NominalGlyph(r)
			if !ok || glyph == 0 {
				t.Errorf("%s: missing glyph for %q (U+%04X)", path, r, r)
			}
		}
	}
}

func TestSystemUIRequiresNativeShaping(t *testing.T) {
	if hasSystemUIFonts(mobileShaper(nil)) {
		t.Fatal("a bundled Go face must not be mistaken for a system font")
	}
}
