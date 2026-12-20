package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/font/gofont"
	"github.com/dyike/keel/gio/font/opentype"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/text"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage/internal/session"
	"github.com/klauspost/compress/zstd"
)

func useAndroidTerminalShaper(t *testing.T) {
	t.Helper()
	faces := append([]font.FontFace(nil), gofont.Collection()...)
	paths := []string{"../app/fonts/NotoSansCJKsc-Regular.otf.zst"}
	if path := os.Getenv("MIRAGE_TEST_ANDROID_MONO_FONT"); path != "" {
		paths = append(paths, path)
	}
	if directory := os.Getenv("MIRAGE_TEST_ANDROID_FONT_DIR"); directory != "" {
		for _, pattern := range []string{"NotoSansSymbols*.ttf", "NotoColorEmoji*.ttf"} {
			extra, _ := filepath.Glob(filepath.Join(directory, pattern))
			paths = append(paths, extra...)
		}
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(path, ".zst") {
			dec, err := zstd.NewReader(nil)
			if err != nil {
				t.Fatal(err)
			}
			data, err = dec.DecodeAll(data, nil)
			dec.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		parsed, err := opentype.ParseCollection(data)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(filepath.Base(path), "NotoSansSymbols") || strings.HasPrefix(filepath.Base(path), "NotoColorEmoji") {
			for i := range parsed {
				parsed[i].Font.Typeface = font.Typeface(strings.TrimSuffix(filepath.Base(path), ".ttf"))
			}
		}
		faces = append(faces, parsed...)
	}
	old := theme.Material.Shaper
	// Avoid CoreText. Use the device font when supplied, otherwise Go Mono
	// exercises the same mixed-font baseline rules on development hosts.
	theme.Material.Shaper = text.NewShaper(text.WithCollection(faces))
	t.Cleanup(func() { theme.Material.Shaper = old })
}

func TestAndroidMixedTerminalMetrics(t *testing.T) { testMixedTerminalMetrics(t, "android") }
func TestIOSMixedTerminalMetrics(t *testing.T)     { testMixedTerminalMetrics(t, "ios") }

func testMixedTerminalMetrics(t *testing.T, platform string) {
	t.Helper()
	useAndroidTerminalShaper(t)
	for _, scale := range []float32{1, 1.5, 2, 3} {
		for _, size := range []int{12, 16, 20, 28} {
			h := &appHarness{size: image.Pt(1000, 800), metric: unit.Metric{PxPerDp: scale, PxPerSp: scale}}
			h.root = core.Func(func(g core.C) core.D {
				cw, ch, baseline := terminalGridMetrics(g, size, terminalTypeface(platform))
				for _, weight := range []font.Weight{font.Normal, font.Bold} {
					for _, style := range []font.Style{font.Regular, font.Italic} {
						for _, sample := range []struct {
							text    string
							columns int
						}{{"M", 1}, {"g", 1}, {"中", 2}, {"国", 2}, {"e\u0301", 1}} {
							label := terminalLabel(sample.text, size)
							label.Font = font.Font{Typeface: terminalTypeface(platform), Weight: weight, Style: style}
							local := g
							local.Constraints.Min = image.Point{}
							local.Constraints.Max = image.Pt(10000, 10000)
							record := op.Record(g.Ops)
							dim := label.Layout(local)
							record.Stop()
							offset := terminalGlyphOffset(dim, cw*sample.columns, baseline)
							if offset.Y < 0 || offset.Y+dim.Size.Y > ch {
								t.Fatalf("%q size %d scale %v clipped vertically: offset=%v glyph=%v row=%d", sample.text, size, scale, offset, dim, ch)
							}
							if offset.X+dim.Size.X > cw*sample.columns {
								t.Fatalf("%q exceeds %d columns: %v cw=%d", sample.text, sample.columns, dim, cw)
							}
						}
					}
				}
				return core.D{Size: g.Constraints.Max}
			})
			h.frame()
		}
	}
}

func TestAndroidTerminalMixedTextPreview(t *testing.T) {
	terminalMixedTextPreview(t, "android")
}

func TestLinuxTerminalMixedTextPreview(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux desktop fonts required")
	}
	terminalMixedTextPreview(t, "linux")
}

func terminalMixedTextPreview(t *testing.T, platform string) {
	t.Helper()
	dir := os.Getenv("MIRAGE_TEST_SCREENSHOTS")
	if dir == "" {
		t.Skip("set MIRAGE_TEST_SCREENSHOTS")
	}
	if platform == "android" {
		useAndroidTerminalShaper(t)
	}
	model := newTerminalModel(t)
	model.engine.Emulator.Resize(90, 24)
	model.engine.Write([]byte("❯ ➜ ← ↓ ↑ → / 😀 😂 🎉 🚀 👍\r\n，。；：！？“”‘’（）【】—… / ┌──┐\r\nTerminal / English + 中文混排\r\nA中B文C测试D / 0123456789\r\n| ABCD | 中文 | EFGH | 测试 |\r\n\x1b[1m| BOLD | 中文 | 0123 | 粗体 |\x1b[0m\r\n\x1b[3m| text | 中文 | ijkl | 斜体 |\x1b[0m\r\n"))
	var frame session.TerminalFrame
	model.SyncScreen(0, 90, 24, &frame)
	h := &appHarness{}
	h.root = core.Func(func(g core.C) core.D {
		p := terminalColors("dark")
		paint.Fill(g.Ops, p.background)
		y := 16
		for _, size := range []int{16, 20, 28} {
			cw, ch, baseline := terminalGridMetrics(g, size, terminalTypeface(platform))
			for row := 0; row < 5; row++ {
				off := op.Offset(image.Pt(16, y+row*ch)).Push(g.Ops)
				cells := frame.Cells[row*90 : (row+1)*90]
				paintTerminalRow(g, cells, terminalRowKey{lo: -1, hi: -1, fontSize: size, palette: p, cw: cw, ch: ch, baseline: baseline, typeface: terminalTypeface(platform)})
				off.Pop()
			}
			y += 5*ch + 24
		}
		return core.D{Size: g.Constraints.Max}
	})
	h.frame()
	f, err := os.Create(filepath.Join(dir, platform+"-mixed-terminal.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, snapshotHarness(t, h)); err != nil {
		t.Fatal(err)
	}
}
