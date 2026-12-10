package ssh

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"path"
	"strings"
	"unicode"

	"github.com/dyike/mirage/internal/clip"
	cryptossh "golang.org/x/crypto/ssh"
)

// ReadImage opens a separate channel on the terminal's authenticated connection.
func (c *Client) ReadImage(ctx context.Context, name string) (image.Image, error) {
	if c == nil || c.client == nil {
		return nil, errors.New("SSH connection is not ready")
	}
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return nil, errors.New("invalid image path")
	}
	var file string
	switch {
	case path.IsAbs(name):
		file = shellQuote(name)
	case strings.HasPrefix(name, "~/"):
		file = `"$HOME"/` + shellQuote(name[2:])
	default:
		return nil, errors.New("the terminal did not report a working directory for this image")
	}
	data, err := withSession(ctx, c.client, func(s *cryptossh.Session) ([]byte, error) {
		out, err := s.StdoutPipe()
		if err != nil {
			return nil, err
		}
		if err := s.Start(posix("f=" + file + `; [ -f "$f" ] && exec cat < "$f"`)); err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(out, clip.MaxBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > clip.MaxBytes {
			return nil, errors.New("image exceeds 32 MiB")
		}
		if err := s.Wait(); err != nil {
			return nil, errors.New("could not read this file on the SSH host")
		}
		return data, nil
	})
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("unsupported or damaged image")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > clip.MaxPixels/cfg.Height {
		return nil, errors.New("image exceeds 32 megapixels")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}
