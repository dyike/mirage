//go:build (darwin && !ios) || windows || (linux && !android) || freebsd || openbsd || netbsd

// Package systemclipboard bridges the OS clipboard without going through
// Gio's text-only clipboard commands.
package systemclipboard

import (
	"context"
	"time"

	"github.com/dyike/mirage/internal/clip"
	"golang.design/x/clipboard"
)

func Read() (clip.Content, error) {
	if err := clipboard.Init(); err != nil {
		return clip.Content{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if data, err := clipboard.Read(ctx, clipboard.FmtImage); err == nil {
		return clip.Content{MIME: clip.PNG, Data: data}, nil
	}
	data, err := clipboard.Read(ctx, clipboard.FmtText)
	if err != nil {
		return clip.Content{}, err
	}
	return clip.Content{MIME: clip.Text, Data: data}, nil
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
