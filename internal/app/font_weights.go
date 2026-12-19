package app

import (
	"github.com/dyike/keel/gio/font"
	gotext "github.com/dyike/keel/typesetting/font"
	"github.com/dyike/keel/typesetting/font/opentype"
	"github.com/dyike/keel/ui/theme"
)

type androidFontMatch struct {
	path  string
	index int
	axes  []gotext.Variation
}

type androidVariableFace struct {
	source font.Face
	axes   []gotext.Variation
}

func (f androidVariableFace) Face() *gotext.Face {
	face := f.source.Face()
	face.SetVariations(f.axes)
	return face
}

// Keep the platform's exact file, collection index and variation coordinates.
// The tab wrapper creates a fresh face, so apply axes after wrapping.
func androidUIFaces(match func(rune, font.Weight) androidFontMatch, load func(string) ([]font.FontFace, error)) ([]font.FontFace, font.Typeface) {
	cache := make(map[string][]font.FontFace)
	var faces []font.FontFace
	var families font.Typeface
	for _, script := range []struct {
		sample rune
		family font.Typeface
	}{{'M', "Android System Sans"}, {'中', "Android System Han"}} {
		for _, weight := range []font.Weight{font.Normal, font.Medium, font.SemiBold, font.Bold} {
			m := match(script.sample, weight)
			parsed, ok := cache[m.path]
			if !ok && m.path != "" {
				parsed, _ = load(m.path)
				cache[m.path] = parsed
			}
			if m.index < 0 || m.index >= len(parsed) {
				if weight == font.Normal {
					break
				}
				continue
			}
			if weight == font.Normal {
				families += script.family + ", "
			}
			face := theme.TabAwareFaces(parsed[m.index : m.index+1])[0]
			face.Font.Typeface = script.family
			face.Font.Weight = weight
			// Android may return the same default axes for every weight.
			// Keep its other axes and request the UI weight on variable fonts.
			axes := []gotext.Variation{{Tag: opentype.MustNewTag("wght"), Value: 400 + float32(weight)}}
			for _, axis := range m.axes {
				if axis.Tag != axes[0].Tag {
					axes = append(axes, axis)
				}
			}
			face.Face = androidVariableFace{face.Face, axes}
			faces = append(faces, face)
		}
	}
	return faces, families + theme.Face
}
