//go:build !android

package skydive

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/dyike/mirage/internal/inputtrace"

	"golang.org/x/image/draw"
)

const liveCodec = "hevc-v1"

// An action marker requests a sample strictly after the input write barrier.
// The OCR guard and the inference server must see the same source snapshot.
type frameMarker struct {
	id       uint64
	snapshot chan image.Image
}

type liveScreen struct {
	size    image.Point
	markers chan frameMarker
}

func (s *liveScreen) mark(ctx context.Context, id uint64) image.Image {
	m := frameMarker{id, make(chan image.Image, 1)}
	select {
	case s.markers <- m:
	case <-ctx.Done():
		return nil
	}
	select {
	case img := <-m.snapshot:
		return img
	case <-ctx.Done():
		return nil
	}
}

func (s *liveScreen) run(ctx context.Context, capture func() image.Image, output chan<- []byte) error {
	dir, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	job, stop := context.WithCancel(ctx)
	cmd := exec.CommandContext(job, filepath.Join(dir, "mirage", "skydive", "skydive-hevc"), "encode", strconv.Itoa(s.size.X), strconv.Itoa(s.size.Y))
	in, err := cmd.StdinPipe()
	if err != nil {
		stop()
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		stop()
		in.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		stop()
		in.Close()
		out.Close()
		return errors.New("无法启动 H.265 编码器，请运行 scripts/setup-skydive --video-only")
	}
	defer func() { stop(); in.Close(); cmd.Wait() }()
	// Drop missed timer ticks before encoding. Never drop an encoded P-frame.
	ticks := time.NewTicker(200 * time.Millisecond)
	defer ticks.Stop()
	scaled := image.NewRGBA(image.Rectangle{Max: s.size})
	var last []byte
	var samples, packets, total int
	defer func() {
		inputtrace.Skydive("video.closed codec=hevc samples=%d packets=%d bytes=%d", samples, packets, total)
	}()
	for ctx.Err() == nil {
		var m frameMarker
		if samples > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case m = <-s.markers:
			case <-ticks.C:
			}
		}
		img := capture()
		if img == nil || img.Bounds().Empty() {
			return errors.New("无法读取远程画面")
		}
		draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), img, img.Bounds(), draw.Src, nil)
		samples++
		msg := binary.BigEndian.AppendUint64([]byte{9}, m.id)
		if !bytes.Equal(scaled.Pix, last) {
			if _, err = in.Write(scaled.Pix); err != nil {
				return fmt.Errorf("H.265 encoder: %w", err)
			}
			var length [4]byte
			if _, err = io.ReadFull(out, length[:]); err != nil {
				return fmt.Errorf("H.265 encoder: %w", err)
			}
			n := binary.BigEndian.Uint32(length[:])
			if n == 0 || n > (4<<20)-9 {
				return errors.New("无效的 H.265 帧")
			}
			msg = append(msg, make([]byte, n)...)
			if _, err = io.ReadFull(out, msg[9:]); err != nil {
				return err
			}
			last = append(last[:0], scaled.Pix...)
			packets++
			total += int(n)
		}
		// Publish the marker before allowing a result to enter the same FIFO.
		select {
		case output <- msg:
		case <-ctx.Done():
			return ctx.Err()
		}
		if m.id != 0 {
			m.snapshot <- img
		}
	}
	return ctx.Err()
}
