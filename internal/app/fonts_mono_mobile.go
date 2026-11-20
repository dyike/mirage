//go:build ios || android

package app

import (
	"embed"
	"fmt"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/font/opentype"
)

// Bundle JetBrains Mono Nerd Font (Regular + Bold, SIL OFL 1.1) for mobile SSH
// terminals so iOS, iPadOS and Android share a crisp, modern coding monospace
// face instead of falling back to Go Mono or Droid Sans Mono.
//
//go:embed fonts/JetBrainsMonoNerdFont-Regular.ttf fonts/JetBrainsMonoNerdFont-Bold.ttf
var mobileMonoAssets embed.FS

func mobileMonoFaces() []font.FontFace {
	files := []struct {
		path   string
		weight font.Weight
	}{
		{"fonts/JetBrainsMonoNerdFont-Regular.ttf", font.Normal},
		{"fonts/JetBrainsMonoNerdFont-Bold.ttf", font.Bold},
	}
	var faces []font.FontFace
	for _, spec := range files {
		data, err := mobileMonoAssets.ReadFile(spec.path)
		if err != nil {
			panic(err)
		}
		parsed, err := opentype.ParseCollectionShared(data)
		if err != nil {
			panic(fmt.Errorf("mirage: load bundled mobile mono font %s: %w", spec.path, err))
		}
		for _, face := range parsed {
			face.Font.Typeface = "Mirage Mono"
			face.Font.Weight = spec.weight
			faces = append(faces, face)
		}
	}
	return faces
}
