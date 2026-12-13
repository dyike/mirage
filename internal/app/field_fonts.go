package app

import (
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/font/opentype"
	"github.com/dyike/keel/gio/text"
	gotext "github.com/dyike/keel/typesetting/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/gomonobold"
	"golang.org/x/image/font/gofont/goregular"
)

// The shaper keeps a horizontal tab in its surrounding font run. Map it
// to whitespace in that face so caret, copy and IME offsets still count
// one original tab. A separate symbol fallback is never selected here.
type fieldCmap struct {
	gotext.Cmap
	blank gotext.GID
}

func (c fieldCmap) Lookup(r rune) (gotext.GID, bool) {
	if r == '\t' {
		return c.blank, true
	}
	return c.Cmap.Lookup(r)
}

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

type fieldFace struct{ source font.Face }

func (f fieldFace) Face() *gotext.Face {
	face := f.source.Face()
	// Share immutable glyph tables, but keep our tab mapping local to this
	// shaper. Default theme faces may be used by independent windows.
	copyFont := *face.Font
	for _, blank := range []rune{'\u2003', '\u3000', ' '} {
		if gid, ok := face.NominalGlyph(blank); ok {
			copyFont.Cmap = fieldCmap{face.Font.Cmap, gid}
			break
		}
	}
	return gotext.NewFace(&copyFont)
}

func tabAwareShaper(faces []font.FontFace, options ...text.ShaperOption) *text.Shaper {
	wrapped := append([]font.FontFace(nil), faces...)
	for i := range wrapped {
		wrapped[i].Face = fieldFace{wrapped[i].Face}
	}
	return text.NewShaper(append(options, text.WithCollection(wrapped))...)
}
