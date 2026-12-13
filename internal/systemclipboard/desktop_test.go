//go:build (darwin && !ios) || windows || (linux && !android)

package systemclipboard

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/dyike/mirage/internal/clip"
	"golang.design/x/clipboard"
)

type fakeDesktopClipboard struct {
	fmts  []clipboard.Format
	items map[clipboard.Format][]byte
	files []string
}

func (f fakeDesktopClipboard) formats(context.Context) ([]clipboard.Format, error) {
	return f.fmts, nil
}

func (f fakeDesktopClipboard) read(_ context.Context, format clipboard.Format) ([]byte, error) {
	data, ok := f.items[format]
	if !ok {
		return nil, clipboard.ErrNoData
	}
	return data, nil
}

func (f fakeDesktopClipboard) readFiles(context.Context) ([]string, error) {
	if len(f.files) == 0 {
		return nil, clipboard.ErrNoData
	}
	return f.files, nil
}

func encodeTestPNG(t *testing.T, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	img.SetNRGBA(0, 0, c)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func encodeTestJPEG(t *testing.T, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDesktopReadForPasteFormatsAndFiles(t *testing.T) {
	ctx := context.Background()
	jpegFmt := clipboard.Register("image/jpeg")
	jpegBytes := encodeTestJPEG(t, color.NRGBA{R: 200, G: 80, B: 40, A: 255})
	pngBytes := encodeTestPNG(t, color.NRGBA{R: 20, G: 160, B: 220, A: 255})

	t.Run("custom jpeg clipboard transcodes to png", func(t *testing.T) {
		fc := fakeDesktopClipboard{
			fmts:  []clipboard.Format{jpegFmt},
			items: map[clipboard.Format][]byte{jpegFmt: jpegBytes},
		}
		gotSync, err := readDesktopImageOrText(ctx, fc, fc.fmts)
		if err != nil || gotSync.MIME != "image/jpeg" {
			t.Fatalf("sync read = %s, err = %v", gotSync.MIME, err)
		}
		items, err := readDesktopForPaste(ctx, fc)
		if err != nil || len(items) != 1 || items[0].MIME != clip.PNG || !bytes.HasPrefix(items[0].Data, pngMagic) {
			t.Fatalf("paste read = %+v, err = %v", items, err)
		}
	})

	t.Run("copied image files upload actual images", func(t *testing.T) {
		dir := t.TempDir()
		first := filepath.Join(dir, "shot1.png")
		second := filepath.Join(dir, "shot2.jpg")
		if err := os.WriteFile(first, pngBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(second, jpegBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		finderIcon := encodeTestPNG(t, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
		fc := fakeDesktopClipboard{
			fmts:  []clipboard.Format{clipboard.FmtText, clipboard.FmtImage, clipboard.FmtFiles},
			items: map[clipboard.Format][]byte{clipboard.FmtText: []byte("shot1.png"), clipboard.FmtImage: finderIcon},
			files: []string{first, second},
		}
		items, err := readDesktopForPaste(ctx, fc)
		if err != nil || len(items) != 2 {
			t.Fatalf("paste files = %d, err = %v", len(items), err)
		}
		if !bytes.Equal(items[0].Data, pngBytes) {
			t.Fatal("copied PNG file was replaced by Finder icon or re-encoded unexpectedly")
		}
		if items[1].MIME != clip.PNG || !bytes.HasPrefix(items[1].Data, pngMagic) {
			t.Fatalf("copied JPEG file not normalized to PNG: %s", items[1].MIME)
		}
	})

	t.Run("non-image file skips finder icon and falls back to text", func(t *testing.T) {
		dir := t.TempDir()
		note := filepath.Join(dir, "notes.txt")
		if err := os.WriteFile(note, []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}
		finderIcon := encodeTestPNG(t, color.NRGBA{R: 9, G: 9, B: 9, A: 255})
		fc := fakeDesktopClipboard{
			fmts:  []clipboard.Format{clipboard.FmtText, clipboard.FmtImage, clipboard.FmtFiles},
			items: map[clipboard.Format][]byte{clipboard.FmtText: []byte("notes.txt"), clipboard.FmtImage: finderIcon},
			files: []string{note},
		}
		items, err := readDesktopForPaste(ctx, fc)
		if err != nil || len(items) != 1 || items[0].MIME != clip.Text || string(items[0].Data) != "notes.txt" {
			t.Fatalf("non-image file paste = %+v, err = %v", items, err)
		}
		gotSync, err := readDesktopImageOrText(ctx, fc, fc.fmts)
		if err != nil || gotSync.MIME != clip.Text || string(gotSync.Data) != "notes.txt" {
			t.Fatalf("non-image file sync = %+v, err = %v", gotSync, err)
		}
	})
}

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
