package skydive

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func recognize(ctx context.Context, img image.Image, lang, mode string) (string, error) {
	if img == nil {
		return "", errors.New("画面不可用")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", errors.New("本机识别不可用")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", errors.New("画面不可用")
	}
	cmd := exec.CommandContext(ctx, "tesseract", "stdin", "stdout", "--tessdata-dir", filepath.Join(dir, "mirage", "skydive"), "-l", lang, "--psm", mode, "-c", "tessedit_create_tsv=1")
	cmd.Env = append(os.Environ(), "OMP_THREAD_LIMIT=3")
	cmd.Stdin = &buf
	out, err := cmd.Output()
	if err != nil {
		return "", errors.New("本机识别不可用，请手动点按")
	}
	return string(out), nil
}
