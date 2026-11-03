//go:build !android

package app

import (
	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/font/opentype"
	"os"
)

func loadSystemFont(path string) ([]font.FontFace, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return opentype.ParseCollectionShared(data)
}
