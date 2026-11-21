//go:build linux && !android

package app

import (
	"os"
	"path/filepath"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/ui/theme"
)

func init() {
	faces := linuxTerminalMonoFaces()
	if len(faces) == 0 {
		return
	}
	faces = append(faces, theme.DefaultFontFaces()...)
	theme.Material.Shaper = tabAwareShaper(faces)
}

func linuxTerminalMonoFaces() []font.FontFace {
	home, _ := os.UserHomeDir()
	roots := []string{"/usr/share/fonts"}
	if home != "" {
		roots = append([]string{filepath.Join(home, ".local/share/fonts")}, roots...)
	}
	families := []struct {
		regular, bold, italic, boldItalic string
	}{
		{"JetBrainsMonoNerdFont-Regular.ttf", "JetBrainsMonoNerdFont-Bold.ttf", "JetBrainsMonoNerdFont-Italic.ttf", "JetBrainsMonoNerdFont-BoldItalic.ttf"},
		{"JetBrainsMono-Regular.ttf", "JetBrainsMono-Bold.ttf", "JetBrainsMono-Italic.ttf", "JetBrainsMono-BoldItalic.ttf"},
		{"FiraCodeNerdFont-Regular.ttf", "FiraCodeNerdFont-Bold.ttf", "", ""},
		{"CascadiaMono.ttf", "CascadiaMono-Bold.ttf", "", ""},
		{"AdwaitaMono-Regular.ttf", "AdwaitaMono-Bold.ttf", "AdwaitaMono-Italic.ttf", "AdwaitaMono-BoldItalic.ttf"},
		{"NotoSansMono-Regular.ttf", "NotoSansMono-Bold.ttf", "", ""},
	}
	findFile := func(name string) string {
		if name == "" {
			return ""
		}
		for _, root := range roots {
			var found string
			_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				if d.Name() == name {
					found = path
					return filepath.SkipAll
				}
				return nil
			})
			if found != "" {
				return found
			}
		}
		return ""
	}
	for _, fam := range families {
		regPath := findFile(fam.regular)
		if regPath == "" {
			continue
		}
		variants := []struct {
			path   string
			weight font.Weight
			style  font.Style
		}{
			{regPath, font.Normal, font.Regular},
			{findFile(fam.bold), font.Bold, font.Regular},
			{findFile(fam.italic), font.Normal, font.Italic},
			{findFile(fam.boldItalic), font.Bold, font.Italic},
		}
		var faces []font.FontFace
		for _, v := range variants {
			if v.path == "" {
				continue
			}
			parsed, err := loadSystemFont(v.path)
			if err != nil {
				continue
			}
			for _, f := range parsed {
				f.Font.Typeface = "Mirage Mono"
				f.Font.Weight = v.weight
				f.Font.Style = v.style
				faces = append(faces, f)
			}
		}
		if len(faces) > 0 {
			return faces
		}
	}
	return nil
}
