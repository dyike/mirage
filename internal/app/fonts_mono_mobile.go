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
//go:embed fonts/JetBrainsMonoNerdFont-Regular.ttf.zst fonts/JetBrainsMonoNerdFont-Bold.ttf.zst
var mobileMonoAssets embed.FS

func mobileMonoFaces() []font.FontFace {
	files := []struct {
		path   string
		weight font.Weight
	}{
		{"fonts/JetBrainsMonoNerdFont-Regular.ttf.zst", font.Normal},
		{"fonts/JetBrainsMonoNerdFont-Bold.ttf.zst", font.Bold},
	}
	var faces []font.FontFace
	for _, spec := range files {
		compressed, err := mobileMonoAssets.ReadFile(spec.path)
		if err != nil {
			panic(err)
		}
		data, err := decompressEmbeddedFont(compressed)
		if err != nil {
			panic(fmt.Errorf("mirage: decompress bundled mobile mono font %s: %w", spec.path, err))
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
