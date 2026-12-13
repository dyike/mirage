//go:build (darwin && !ios) || windows || (linux && !android) || freebsd || openbsd || netbsd

// Package systemclipboard bridges the OS clipboard without going through
// Gio's text-only clipboard commands.
package systemclipboard

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dyike/mirage/internal/clip"
	"golang.design/x/clipboard"
)

const maxPasteImageFiles = 16

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

var desktopImageMIMEs = []struct {
	raw       string
	canonical string
}{
	{"image/tiff", "image/tiff"},
	{"image/webp", "image/webp"},
	{"image/jpeg", "image/jpeg"},
	{"image/jpg", "image/jpeg"},
	{"image/pjpeg", "image/jpeg"},
	{"image/bmp", "image/bmp"},
	{"image/x-bmp", "image/bmp"},
	{"image/x-ms-bmp", "image/bmp"},
	{"image/gif", "image/gif"},
}

type desktopClipboard interface {
	formats(ctx context.Context) ([]clipboard.Format, error)
	read(ctx context.Context, f clipboard.Format) ([]byte, error)
	readFiles(ctx context.Context) ([]string, error)
}

type osDesktopClipboard struct{}

func (osDesktopClipboard) formats(ctx context.Context) ([]clipboard.Format, error) {
	return clipboard.Formats(ctx)
}

func (osDesktopClipboard) read(ctx context.Context, f clipboard.Format) ([]byte, error) {
	return clipboard.Read(ctx, f)
}

func (osDesktopClipboard) readFiles(ctx context.Context) ([]string, error) {
	return clipboard.ReadFiles(ctx)
}

func Read() (clip.Content, error) {
	if err := clipboard.Init(); err != nil {
		return clip.Content{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	formats, _ := osDesktopClipboard{}.formats(ctx)
	return readDesktopImageOrText(ctx, osDesktopClipboard{}, formats)
}

// ReadForPaste reads clipboard text, rich images (PNG/JPEG/WebP/TIFF/BMP/GIF),
// or image files copied in a desktop file manager, normalizing images to PNG.
func ReadForPaste() ([]clip.Content, error) {
	if err := clipboard.Init(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return readDesktopForPaste(ctx, osDesktopClipboard{})
}

func readDesktopForPaste(ctx context.Context, c desktopClipboard) ([]clip.Content, error) {
	formats, _ := c.formats(ctx)
	if slices.Contains(formats, clipboard.FmtFiles) {
		paths, err := c.readFiles(ctx)
		if err == nil && len(paths) > 0 && allImagePaths(paths) {
			if len(paths) > maxPasteImageFiles {
				return nil, errors.New("clipboard has too many image files")
			}
			items := make([]clip.Content, 0, len(paths))
			for _, p := range paths {
				img, err := readLocalImageFile(p)
				if err != nil {
					return nil, err
				}
				items = append(items, img)
			}
			return items, nil
		}
		// Non-image file copies on macOS also publish Finder's file icon as
		// public.tiff; skip image formats and fall back to text.
		data, err := c.read(ctx, clipboard.FmtText)
		if err != nil {
			return nil, err
		}
		return []clip.Content{{MIME: clip.Text, Data: data}}, nil
	}
	content, err := readDesktopImageOrText(ctx, c, formats)
	if err != nil {
		return nil, err
	}
	if content.MIME != clip.Text {
		content, err = ensurePNG(content)
		if err != nil {
			return nil, err
		}
	}
	return []clip.Content{content}, nil
}

func readDesktopImageOrText(ctx context.Context, c desktopClipboard, formats []clipboard.Format) (clip.Content, error) {
	if !slices.Contains(formats, clipboard.FmtFiles) {
		if len(formats) == 0 || slices.Contains(formats, clipboard.FmtImage) {
			if data, err := c.read(ctx, clipboard.FmtImage); err == nil && len(data) > 0 {
				return clip.Content{MIME: clip.PNG, Data: data}, nil
			}
		}
		for _, candidate := range desktopImageMIMEs {
			for _, f := range formats {
				if f != clipboard.FmtText && f != clipboard.FmtImage && f != clipboard.FmtFiles && strings.EqualFold(f.MIME(), candidate.raw) {
					if data, err := c.read(ctx, f); err == nil && len(data) > 0 {
						return clip.Content{MIME: candidate.canonical, Data: data}, nil
					}
				}
			}
		}
	}
	data, err := c.read(ctx, clipboard.FmtText)
	if err != nil {
		return clip.Content{}, err
	}
	return clip.Content{MIME: clip.Text, Data: data}, nil
}

func imageMIMEForPath(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return clip.PNG
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".tif", ".tiff":
		return "image/tiff"
	default:
		return ""
	}
}

func allImagePaths(paths []string) bool {
	for _, p := range paths {
		if imageMIMEForPath(p) == "" {
			return false
		}
	}
	return len(paths) > 0
}

func readLocalImageFile(path string) (clip.Content, error) {
	mime := imageMIMEForPath(path)
	if mime == "" {
		return clip.Content{}, clip.ErrUnsupported
	}
	info, err := os.Stat(path)
	if err != nil {
		return clip.Content{}, err
	}
	if !info.Mode().IsRegular() {
		return clip.Content{}, clip.ErrUnsupported
	}
	if info.Size() <= 0 {
		return clip.Content{}, clip.ErrEmpty
	}
	if info.Size() > clip.MaxBytes {
		return clip.Content{}, errors.New("clipboard image exceeds 32 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return clip.Content{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, clip.MaxBytes+1))
	if err != nil {
		return clip.Content{}, err
	}
	if len(data) > clip.MaxBytes {
		return clip.Content{}, errors.New("clipboard image exceeds 32 MiB")
	}
	return ensurePNG(clip.Content{MIME: mime, Data: data})
}

func ensurePNG(content clip.Content) (clip.Content, error) {
	if content.MIME == clip.PNG && len(content.Data) <= clip.MaxBytes && bytes.HasPrefix(content.Data, pngMagic) {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(content.Data))
		if err == nil && cfg.Width > 0 && cfg.Height > 0 && uint64(cfg.Width)*uint64(cfg.Height) <= clip.MaxPixels {
			return content, nil
		}
	}
	return content.Normalize()
}

func Write(content clip.Content) error {
	if err := clipboard.Init(); err != nil {
		return err
	}
	content, err := content.Normalize()
	if err != nil {
		return err
	}
	format := clipboard.FmtText
	if content.MIME == clip.PNG {
		format = clipboard.FmtImage
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = clipboard.Write(ctx, format, content.Data)
	return err
}
