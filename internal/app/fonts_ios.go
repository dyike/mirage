//go:build ios

package app

import (
	"embed"
	"fmt"
	"github.com/dyike/keel/gio/font/opentype"

	"github.com/dyike/keel/ui/theme"
)

// Keep a portable CJK outline font in the app: Keel's Go renderer cannot use
// iOS's system font files reliably. License and source are next to the asset.
//
//go:embed fonts/NotoSansCJKsc-Regular.otf.zst fonts/OFL.txt
var iosFontAssets embed.FS

func init() {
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
	faces = append(mobileMonoFaces(), faces...)
	theme.Material.Shaper = mobileShaper(faces)
}
