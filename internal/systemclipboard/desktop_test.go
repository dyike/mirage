//go:build (darwin && !ios) || windows || (linux && !android)

package systemclipboard

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"testing"

	"github.com/dyike/mirage/internal/clip"
)

func TestNativeClipboardTextAndImage(t *testing.T) {
	if os.Getenv("MIRAGE_CLIPBOARD_NATIVE_TEST") != "1" {
		t.Skip("set MIRAGE_CLIPBOARD_NATIVE_TEST=1 for a native clipboard round trip")
	}
	original, err := Read()
	if err != nil {
		t.Skip("original clipboard is not supported; keep it untouched")
	}
	defer func() {
		if err := Write(original); err != nil {
			t.Error("restore clipboard:", err)
		}
	}()
	var data bytes.Buffer
	image := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	if err := png.Encode(&data, image); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []clip.Content{{MIME: clip.Text, Data: []byte("Mirage 双向文本 👋")}, {MIME: clip.PNG, Data: data.Bytes()}} {
		want, err := sample.Normalize()
		if err != nil {
			t.Fatal(err)
		}
		if err := Write(want); err != nil {
			t.Fatal(err)
		}
		got, err := Read()
		if err != nil {
			t.Fatal(err)
		}
		got, err = got.Normalize()
		if err != nil || got.Hash() != want.Hash() {
			t.Fatalf("native %s round trip failed: %v", want.MIME, err)
		}
	}
}
