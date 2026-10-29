//go:build android

// clipboardcheck is a device-only entry point. Build with build-android.py
// --main ./internal/systemclipboard/internal/clipboardcheck; it reports only
// synthetic sample results and restores the original supported clipboard.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/mirage/internal/clip"
	"github.com/dyike/mirage/internal/systemclipboard"
)

type checkView struct {
	once   sync.Once
	status string
}

func (v *checkView) Render(cx *el.Context) el.Element {
	v.once.Do(func() {
		time.AfterFunc(time.Second, func() {
			status := "PASS: native UTF-8 text, PNG content URI, image decode, clipboard restoration"
			if strings.HasSuffix(app.ID, ".clipboardsender") {
				status = "PASS: published synthetic PNG content URI"
			}
			if strings.HasSuffix(app.ID, ".clipboardreceiver") {
				status = "PASS: another app read and decoded the private PNG URI"
			}
			if strings.HasSuffix(app.ID, ".clipboardguard") {
				status = "PASS: background writes blocked; other app PNG preserved on return"
			}
			if err := check(); err != nil {
				status = "FAIL: " + err.Error()
			}
			if directory, err := app.DataDir(); err == nil {
				_ = os.WriteFile(filepath.Join(directory, "clipboard-check.txt"), []byte(status), 0o600)
			}
			fmt.Println(status)
			core.Update(func() { v.status = status })
		})
	})
	return el.Div().Grow().Bg(theme.RGB(0xffffff)).TextColor(theme.RGB(0x111111)).Center().P(24).Child(el.Text(v.status))
}

func check() (result error) {
	if strings.HasSuffix(app.ID, ".clipboardguard") {
		return checkFocusGuard()
	}
	if strings.HasSuffix(app.ID, ".clipboardsender") {
		return systemclipboard.Write(picture())
	}
	if strings.HasSuffix(app.ID, ".clipboardreceiver") {
		got, err := systemclipboard.Read()
		if err != nil {
			return err
		}
		got, err = got.Normalize()
		want, _ := picture().Normalize()
		if err != nil || got.Hash() != want.Hash() {
			return fmt.Errorf("cross-app image URI did not round-trip: %v", err)
		}
		return nil
	}
	original, err := systemclipboard.Read()
	if errors.Is(err, clip.ErrEmpty) {
		original, err = clip.Content{MIME: clip.Text}, nil
	}
	if err != nil {
		return fmt.Errorf("original clipboard unavailable; kept untouched: %w", err)
	}
	defer func() {
		if err := systemclipboard.Write(original); err != nil {
			result = fmt.Errorf("restore clipboard: %w", err)
		}
	}()
	for _, sample := range []clip.Content{{MIME: clip.Text, Data: []byte("Mirage Android 双向复制 👋")}, picture()} {
		want, err := sample.Normalize()
		if err != nil {
			return err
		}
		if err := systemclipboard.Write(want); err != nil {
			return err
		}
		got, err := systemclipboard.Read()
		if err != nil {
			return err
		}
		got, err = got.Normalize()
		if err != nil || got.Hash() != want.Hash() {
			return fmt.Errorf("%s did not round-trip", want.MIME)
		}
	}
	return nil
}

// The controller launches the sender app after "waiting for background", then
// returns here after "background protected". Only synthetic samples are used.
func checkFocusGuard() error {
	directory, err := app.DataDir()
	if err != nil {
		return err
	}
	phase := func(value string) {
		_ = os.WriteFile(filepath.Join(directory, "clipboard-phase.txt"), []byte(value), 0600)
	}
	if err := systemclipboard.Write(clip.Content{MIME: clip.Text, Data: []byte("synthetic original")}); err != nil {
		return err
	}
	phase("waiting for background")
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := systemclipboard.Read(); err != nil {
			if err := systemclipboard.Write(clip.Content{MIME: clip.Text, Data: []byte("stale Mac value")}); err == nil {
				return errors.New("background clipboard write was allowed")
			}
			phase("background protected")
			for time.Now().Before(deadline) {
				got, err := systemclipboard.Read()
				if err == nil {
					got, err = got.Normalize()
					want, _ := picture().Normalize()
					if err != nil || got.Hash() != want.Hash() {
						return errors.New("copy made in another app was overwritten")
					}
					phase("PASS: foreground read restored; other app PNG preserved")
					return nil
				}
				time.Sleep(100 * time.Millisecond)
			}
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("focus guard test timed out")
}

func picture() clip.Content {
	img := image.NewNRGBA(image.Rect(0, 0, 7, 3))
	img.SetNRGBA(1, 1, color.NRGBA{R: 255, B: 97, A: 255})
	var data bytes.Buffer
	if err := png.Encode(&data, img); err != nil {
		panic(err)
	}
	return clip.Content{MIME: clip.PNG, Data: data.Bytes()}
}

func main() {
	view := &checkView{status: "Checking native clipboard…"}
	window.Open(window.Options{Title: "Mirage Clipboard Check", Width: 420, Height: 300, Content: el.Root(view)})
	window.Main()
}
