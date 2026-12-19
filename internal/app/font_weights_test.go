package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/text"
	gotext "github.com/dyike/keel/typesetting/font"
	"github.com/dyike/keel/typesetting/font/opentype"
	"github.com/dyike/keel/ui/theme"
	"golang.org/x/image/math/fixed"
)

// Use variable fonts pulled from a Pixel, without bundling system fonts.
func TestAndroidUIWeights(t *testing.T) {
	dir := os.Getenv("MIRAGE_TEST_ANDROID_FONT_DIR")
	if dir == "" {
		t.Skip("set MIRAGE_TEST_ANDROID_FONT_DIR to device fonts")
	}
	match := func(ch rune, w font.Weight) androidFontMatch {
		name, index := "Roboto-Regular.ttf", 0
		if ch == '中' {
			name, index = "NotoSansCJK-Regular.ttc", 2
		}
		return androidFontMatch{path: filepath.Join(dir, name), index: index, axes: []gotext.Variation{{Tag: opentype.MustNewTag("wght"), Value: 400}}}
	}
	faces, family := androidUIFaces(match, loadSystemFont)
	if len(faces) != 8 {
		t.Fatalf("expected 8 system faces, got %d", len(faces))
	}
	for _, f := range faces {
		coords := f.Face.Face().Coords()
		if f.Font.Weight == font.Bold && !slices.ContainsFunc(coords, func(v gotext.VarCoord) bool { return v > 0 }) {
			t.Fatal("bold retained default axes")
		}
		if len(coords) == 0 {
			t.Fatal("variable axes lost")
		}
	}
	sh := text.NewShaper(text.NoSystemFonts(), text.WithCollection(faces))
	for _, sample := range []string{"M", "连"} {
		seen := map[text.GlyphID]bool{}
		for _, w := range []font.Weight{font.Normal, font.Medium, font.Bold} {
			sh.LayoutString(text.Parameters{Font: font.Font{Typeface: family, Weight: w}, PxPerEm: fixed.I(40), MaxWidth: 200}, sample)
			glyph, ok := sh.NextGlyph()
			if !ok || seen[glyph.ID] {
				t.Fatalf("%s: missing or repeated face for %v", sample, w)
			}
			seen[glyph.ID] = true
		}
	}
}

func TestAndroidSystemFamilySelection(t *testing.T) {
	loads := map[string]int{}
	load := func(path string) ([]font.FontFace, error) {
		loads[path]++
		return []font.FontFace{{Font: font.Font{Typeface: "OEM UI"}}}, nil
	}
	match := func(ch rune, w font.Weight) androidFontMatch {
		if ch == '中' {
			return androidFontMatch{path: "missing.ttc", index: 2}
		}
		if w == font.Bold {
			return androidFontMatch{path: "brand-bold.ttf"}
		}
		return androidFontMatch{path: "brand.ttf"}
	}
	faces, family := androidUIFaces(match, load)
	if len(faces) != 4 || family != "Android System Sans, "+theme.Face || loads["brand.ttf"] != 1 || loads["brand-bold.ttf"] != 1 {
		t.Fatalf("unexpected system selection: %v, %q, %v", len(faces), family, loads)
	}
	faces, family = androidUIFaces(func(rune, font.Weight) androidFontMatch { return androidFontMatch{} }, load)
	if len(faces) != 0 || family != theme.Face {
		t.Fatal("missing system fonts should retain theme fallback")
	}
}
