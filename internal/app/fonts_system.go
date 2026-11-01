package app

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/font/opentype"
)

// Android's font discovery is unavailable to the Go shaper. Register system
// symbols and color emoji explicitly, including OEM split symbol collections.
func androidTerminalFallbackFaces(directory string) []font.FontFace {
	var faces []font.FontFace
	for _, pattern := range []string{"NotoSansSymbols*.ttf", "NotoColorEmoji*.ttf"} {
		paths, _ := filepath.Glob(filepath.Join(directory, pattern))
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			parsed, err := opentype.ParseCollection(data)
			if err != nil {
				continue
			}
			for _, face := range parsed {
				// Split Android fonts may share identical internal family names.
				// Keep both registered instead of allowing one to replace the other.
				face.Font.Typeface = font.Typeface(strings.TrimSuffix(filepath.Base(path), ".ttf"))
				faces = append(faces, face)
			}
		}
	}
	return faces
}
