package ui

import (
	"fmt"
	"testing"

	"github.com/dyike/keel/ui/kit"
)

func TestIconsParse(t *testing.T) {
	for name, body := range iconPaths {
		src := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#000" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">%s</svg>`, body)
		if _, err := kit.SVGIcon([]byte(src)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
