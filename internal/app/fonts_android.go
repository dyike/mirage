package app

import (
	"encoding/xml"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/font/opentype"
	"github.com/dyike/keel/ui/theme"
)

func init() {
	// Read Android's monospace family explicitly: the Go font scanner cannot
	// rely on a usable user cache directory in an Android application.
	var config struct {
		Families []struct {
			Name  string   `xml:"name,attr"`
			Fonts []string `xml:"font"`
		} `xml:"family"`
	}
	var paths []string
	if data, err := os.ReadFile("/system/etc/fonts.xml"); err == nil && xml.Unmarshal(data, &config) == nil {
		for _, family := range config.Families {
			if family.Name == "monospace" {
				for _, name := range family.Fonts {
					paths = append(paths, filepath.Join("/system/fonts", filepath.Base(strings.TrimSpace(name))))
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
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		parsed, err := opentype.ParseCollection(data)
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
	// Include Keel's Android CJK families in the tab-aware collection.
	for _, path := range []string{"/system/fonts/NotoSansCJK-Regular.ttc", "/system/fonts/NotoSansSC-Regular.otf"} {
		if data, err := os.ReadFile(path); err == nil {
			if cjk, err := opentype.ParseCollectionShared(data); err == nil {
				faces = append(faces, cjk...)
				break
			}
		}
	}
	faces = append(faces, androidTerminalFallbackFaces("/system/fonts")...)
	theme.Material.Shaper = mobileShaper(faces)
}
