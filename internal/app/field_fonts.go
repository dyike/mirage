package app

import (
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/font/opentype"
	"github.com/dyike/keel/gio/text"
	"github.com/dyike/keel/ui/theme"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
)

func mobileShaper(faces []font.FontFace) *text.Shaper {
	for _, data := range [][]byte{goregular.TTF, gobold.TTF, goitalic.TTF, gomono.TTF, gomonobold.TTF} {
		added, err := opentype.ParseCollectionShared(data)
		if err != nil {
			panic(err)
		}
		faces = append(faces, added...)
	}
	// Only bundled faces have the tab mapping. A system CJK face with the
	// same family name can otherwise win font matching and draw a missing glyph.
	return tabAwareShaper(faces, text.NoSystemFonts())
}

func tabAwareShaper(faces []font.FontFace, options ...text.ShaperOption) *text.Shaper {
	return theme.NewTabAwareShaper(faces, options...)
}

// Apple's UI fonts may expose character mappings without outlines readable
// by the Go renderer. Require native glyphs for both scripts before switching.
func hasSystemUIFonts(sh *text.Shaper) bool {
	for _, sample := range []string{"A", "中"} {
		sh.LayoutString(text.Parameters{Font: font.Font{Typeface: "system-ui"}, PxPerEm: fixed.I(17), MaxWidth: 128}, sample)
		g, ok := sh.NextGlyph()
		if !ok {
			return false
		}
		if native, _, gid, ok := sh.BorrowGlyphNativeFont(g.ID); !ok || native == 0 || gid == 0 {
			return false
		}
	}
	return true
}
