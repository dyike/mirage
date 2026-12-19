//go:build ios

package app

import (
	"embed"
	"fmt"

	"github.com/dyike/keel/gio/font/opentype"
	"github.com/dyike/keel/gio/text"
	"github.com/dyike/keel/ui/theme"
)

// Keep an outline fallback for devices where CoreText is unavailable.
// The Go renderer cannot read every system CJK outline format.
//
//go:embed fonts/NotoSansCJKsc-Regular.otf.zst fonts/OFL.txt
var iosFontAssets embed.FS

func init() {
	mono := mobileMonoFaces()
	sh := text.NewShaper(text.WithPlatformFonts(), text.WithCollection(mono))
	if hasSystemUIFonts(sh) {
		theme.Material.Face = "system-ui"
		theme.Material.Shaper = sh
		return
	}
	compressed, err := iosFontAssets.ReadFile("fonts/NotoSansCJKsc-Regular.otf.zst")
	if err != nil {
		panic(err)
	}
	data, err := decompressEmbeddedFont(compressed)
	if err != nil {
		panic(fmt.Errorf("mirage: decompress bundled iOS Chinese font: %w", err))
	}
	faces, err := opentype.ParseCollectionShared(data)
	if err != nil {
		panic(fmt.Errorf("mirage: load bundled iOS Chinese font: %w", err))
	}
	faces = append(mono, faces...)
	theme.Material.Shaper = mobileShaper(faces)
}
