package app

import (
	"encoding/xml"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/text"
	"github.com/dyike/keel/ui/theme"
)

func init() {
	// Read Android's monospace family explicitly: the Go font scanner cannot
	// rely on a usable user cache directory in an Android application.
	var config struct {
		Families []struct {
			Name  string `xml:"name,attr"`
			Fonts []struct {
				Name   string `xml:",chardata"`
				Weight int    `xml:"weight,attr"`
				Index  int    `xml:"index,attr"`
				Style  string `xml:"style,attr"`
			} `xml:"font"`
		} `xml:"family"`
	}
	var paths []string
	legacy := make(map[font.Weight]androidFontMatch)
	if data, err := os.ReadFile("/system/etc/fonts.xml"); err == nil && xml.Unmarshal(data, &config) == nil {
		for _, family := range config.Families {
			for _, entry := range family.Fonts {
				path := filepath.Join("/system/fonts", filepath.Base(strings.TrimSpace(entry.Name)))
				switch family.Name {
				case "monospace":
					paths = append(paths, path)
				case "sans-serif":
					if entry.Style != "italic" {
						w := font.Weight(entry.Weight - 400)
						if entry.Weight == 0 {
							w = font.Normal
						}
						legacy[w] = androidFontMatch{path: path, index: entry.Index}
					}
				}
			}
		}
	}
	if len(paths) == 0 {
		paths = []string{"/system/fonts/DroidSansMono.ttf", "/system/fonts/NotoSansMono-Regular.ttf"}
	}
	var faces []font.FontFace
	seen := make(map[string]bool)
	for _, path := range paths {
		if seen[path] {
			continue
		}
		seen[path] = true
		parsed, err := loadSystemFont(path)
		if err != nil {
			continue
		}
		for _, face := range parsed {
			// Android's generic family name need not match the font's internal name.
			face.Font.Typeface = "Android System Monospace"
			faces = append(faces, face)
		}
	}
	if len(faces) == 0 {
		log.Print("mirage: Android system monospace unavailable; using fallback")
	}
	// Prepend the bundled modern coding monospace face ("Mirage Mono") ahead of
	// Android's system monospace and fallback tables.
	faces = append(mobileMonoFaces(), faces...)
	faces = append(faces, androidTerminalFallbackFaces("/system/fonts")...)
	faces = append(faces, theme.DefaultFontFaces()...)
	match := func(ch rune, w font.Weight) androidFontMatch {
		m := matchAndroidFont(ch, w)
		if m.path == "" && ch == 'M' {
			return legacy[w]
		}
		return m
	}
	ui, family := androidUIFaces(match, loadSystemFont)
	theme.Material.Face = family
	theme.Material.Shaper = text.NewShaper(text.WithCollection(append(ui, theme.TabAwareFaces(faces)...)))
}
