//go:build android

package main

import (
	"fmt"
	"github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/window"
	_ "github.com/dyike/mirage/internal/systemclipboard"
	"github.com/dyike/mirage/internal/terminalemoji"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type view struct {
	once   sync.Once
	status string
}

func (v *view) Render(cx *el.Context) el.Element {
	v.once.Do(func() {
		time.AfterFunc(time.Second, func() {
			status := check()
			fmt.Println(status)
			core.Update(func() { v.status = status })
		})
	})
	return el.Div().Grow().Center().Child(el.Text(v.status))
}
func check() string {
	samples := []string{"😀", "😂", "🎉", "🚀", "👍🏽", "👩‍💻", "🇨🇳", "❤️", "1️⃣", "✅"}
	result := image.NewNRGBA(image.Rect(0, 0, len(samples)*64, 64))
	for i, s := range samples {
		bitmap := terminalemoji.Render(s, 48, 64, 64)
		if bitmap == nil {
			return "FAIL: " + s
		}
		visible := false
		for y := 0; y < 64; y++ {
			for x := 0; x < 64; x++ {
				_, _, _, a := bitmap.At(x, y).RGBA()
				visible = visible || a != 0
			}
		}
		if !visible {
			return "FAIL empty: " + s
		}
		draw.Draw(result, image.Rect(i*64, 0, (i+1)*64, 64), bitmap, image.Point{}, draw.Src)
	}
	directory, err := app.DataDir()
	if err != nil {
		return err.Error()
	}
	f, err := os.Create(filepath.Join(directory, "emoji.png"))
	if err != nil {
		return err.Error()
	}
	defer f.Close()
	if err := png.Encode(f, result); err != nil {
		return err.Error()
	}
	return "PASS: native emoji, skin tone, ZWJ, flag, keycap"
}
func main() {
	window.Open(window.Options{Title: "Mirage Emoji Check", Width: 420, Height: 300, Content: el.Root(&view{status: "Checking native emoji…"})})
	window.Main()
}
