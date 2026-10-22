package rdp

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"strings"
	"testing"
)

// A terminal all-zero run, written independently of the coefficient parser.
func progressiveZeroRun(n int) []byte {
	kp, k := 8, 1
	var b strings.Builder
	for n >= 1<<k {
		b.WriteByte('0')
		n -= 1 << k
		kp = min(80, kp+4)
		k = kp / 8
	}
	b.WriteByte('1')
	if k > 0 {
		fmt.Fprintf(&b, "%0*b", k, n)
	}
	return rfxBits(b.String())
}

func progressiveFrame(region []byte) []byte {
	return gfxBlock(rfxBlock(0xccc1, append(gfxDwords(0), gfxWords(1)...)), region, rfxBlock(0xccc2, nil))
}
func progressiveContextBlock(flags byte) []byte {
	return rfxBlock(0xccc3, append(append([]byte{0}, gfxWords(64)...), flags))
}

func progressiveRegion(reduced bool, clips []image.Rectangle, quant, prog []byte, tiles ...[]byte) []byte {
	flag := byte(0)
	if reduced {
		flag = 1
	}
	data := bytes.Join(tiles, nil)
	b := append([]byte{64}, gfxWords(uint16(len(clips)))...)
	b = append(b, byte(len(quant)/5), byte(len(prog)/16), flag)
	b = append(b, gfxWords(uint16(len(tiles)))...)
	b = append(b, gfxDwords(uint32(len(data)))...)
	for _, r := range clips {
		b = append(b, gfxWords(uint16(r.Min.X), uint16(r.Min.Y), uint16(r.Dx()), uint16(r.Dy()))...)
	}
	b = append(b, quant...)
	b = append(b, prog...)
	return rfxBlock(0xccc4, append(b, data...))
}

func progressiveFirst(typ uint16, x, y uint16, flags, quality byte) []byte {
	b := append([]byte{0, 0, 0}, gfxWords(x, y)...)
	b = append(b, flags)
	if typ == 0xccc6 {
		b = append(b, quality)
	}
	data := progressiveZeroRun(4096)
	for range 3 {
		b = append(b, gfxWords(uint16(len(data)))...)
	}
	b = append(b, 0, 0) // ignored tail
	for range 3 {
		b = append(b, data...)
	}
	return rfxBlock(typ, b)
}

func progressiveUpgrade(quality byte, reduced bool) []byte {
	nonLL, ll := 4032, 64
	if reduced {
		nonLL, ll = 4015, 81
	}
	srl := append(progressiveZeroRun(nonLL), 0)
	raw := make([]byte, (ll+7)/8)
	b := append([]byte{0, 0, 0}, gfxWords(0, 0)...)
	b = append(b, quality)
	for range 3 {
		b = append(b, gfxWords(uint16(len(srl)), uint16(len(raw)))...)
	}
	for range 3 {
		b = append(b, srl...)
		b = append(b, raw...)
	}
	return rfxBlock(0xccc7, b)
}

func TestProgressiveSimpleParallelAndSharedFrameCoverage(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		d := progressiveDecoder{}
		pool := rfxDecoder{}
		dst := testBitmap(128, 128)
		quant := bytes.Repeat([]byte{0x11}, 5)
		region := progressiveRegion(reduced, []image.Rectangle{dst.bounds()}, quant, nil, progressiveFirst(0xccc5, 0, 0, 0, 255), progressiveFirst(0xccc5, 1, 0, 0, 255), progressiveFirst(0xccc5, 0, 1, 0, 255), progressiveFirst(0xccc5, 1, 1, 0, 255))
		data := gfxBlock(progressiveContextBlock(1), progressiveFrame(region))
		if _, err := d.decode(&pool, 1, *dst, 7, 1, data); err != nil {
			pool.close()
			d.close()
			t.Fatal(err)
		}
		if !bytes.Equal(dst.pix, bytes.Repeat([]byte{128, 128, 128, 255}, 128*128)) {
			t.Fatal("zero coefficient tile")
		}
		// A later region in the same logical GFX frame can refer to tiles
		// decoded in an earlier codec frame, without retransmitting them.
		reuse := progressiveFrame(progressiveRegion(reduced, []image.Rectangle{image.Rect(8, 8, 120, 120)}, nil, nil))
		if _, err := d.decode(&pool, 1, *dst, 7, 1, reuse); err != nil {
			t.Fatal("shared-frame coverage", err)
		}
		// Tiles from earlier graphics frames are already drawn; a region
		// covering them is accepted and leaves their pixels in place.
		if _, err := d.decode(&pool, 1, *dst, 7, 2, reuse); err != nil {
			t.Fatal("region over earlier-frame tiles", err)
		}
		if !bytes.Equal(dst.pix, bytes.Repeat([]byte{128, 128, 128, 255}, 128*128)) {
			t.Fatal("earlier-frame tile pixels")
		}
		pool.close()
		d.close()
	}
}

func TestProgressiveFirstUpgradeAndContextDeletion(t *testing.T) {
	d := progressiveDecoder{}
	pool := rfxDecoder{}
	defer pool.close()
	defer d.close()
	dst := testBitmap(64, 64)
	quant := bytes.Repeat([]byte{0x11}, 5)
	prog := append([]byte{50}, bytes.Repeat([]byte{0x11}, 15)...)
	first := progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, quant, prog, progressiveFirst(0xccc6, 0, 0, 0, 0)))
	if _, err := d.decode(&pool, 1, *dst, 9, 1, gfxBlock(progressiveContextBlock(1), first)); err != nil {
		t.Fatal(err)
	}
	tile := d.store.surfaces[1].tiles[0]
	if !tile.state.active || tile.state.positions[0][0] != 2 {
		t.Fatal("initial quality state")
	}
	upgrade := progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, quant, nil, progressiveUpgrade(255, true)))
	if _, err := d.decode(&pool, 1, *dst, 9, 2, upgrade); err != nil {
		t.Fatal("upgrade", err)
	}
	if tile.state.active || tile.state.positions[0][0] != 1 {
		t.Fatal("final quality state")
	}
	if !bytes.Equal(dst.pix, bytes.Repeat([]byte{128, 128, 128, 255}, 64*64)) {
		t.Fatal("upgraded pixels")
	}
	if err := d.store.deleteContext(1, 9); err != nil || tile.state == nil || !tile.initialized {
		t.Fatal("context lifetime", err)
	}
	difference := gfxBlock(progressiveContextBlock(1), progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, quant, nil, progressiveFirst(0xccc5, 0, 0, 1, 255))))
	if _, err := d.decode(&pool, 1, *dst, 10, 3, difference); err != nil {
		t.Fatal("difference after context deletion", err)
	}
	pool.close()
	d.close()
	if d.store.used != 0 {
		t.Fatal("state budget leaked")
	}
}

// Windows sends difference tiles in a context without RFX_SUBBAND_DIFFING,
// including for a tile it never sent (flags 0xc5 observed).
func TestProgressiveDifferenceWithoutSubbandDiffing(t *testing.T) {
	d := progressiveDecoder{}
	pool := rfxDecoder{}
	defer pool.close()
	defer d.close()
	dst := testBitmap(64, 64)
	quant := bytes.Repeat([]byte{0x11}, 5)
	first := progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, quant, nil, progressiveFirst(0xccc6, 0, 0, 0xc5, 255)))
	if _, err := d.decode(&pool, 1, *dst, 9, 1, gfxBlock(progressiveContextBlock(0), first)); err != nil {
		t.Fatal(err)
	}
	tile := d.store.surfaces[1].tiles[0]
	if !tile.initialized {
		t.Fatal("tile not decoded")
	}
	// A zero difference keeps existing coefficients; a plain tile replaces them.
	for c := range 3 {
		for i := range tile.current[c] {
			tile.current[c][i] = int32(i%7 - 3)
		}
	}
	want := tile.current
	diff := progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, quant, nil, progressiveFirst(0xccc6, 0, 0, 1, 255)))
	if _, err := d.decode(&pool, 1, *dst, 9, 2, diff); err != nil || tile.current != want {
		t.Fatal("difference tile replaced coefficients", err)
	}
	plain := progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, quant, nil, progressiveFirst(0xccc6, 0, 0, 0, 255)))
	if _, err := d.decode(&pool, 1, *dst, 9, 3, plain); err != nil || tile.current == want {
		t.Fatal("plain tile kept old coefficients", err)
	}
}

// Windows can upgrade a tile in a different encoding context than its
// first pass; the tile's shared sign state carries over.
func TestProgressiveUpgradeInAnotherContext(t *testing.T) {
	d := progressiveDecoder{}
	pool := rfxDecoder{}
	defer pool.close()
	defer d.close()
	dst := testBitmap(64, 64)
	quant := bytes.Repeat([]byte{0x11}, 5)
	prog := append([]byte{50}, bytes.Repeat([]byte{0x11}, 15)...)
	first := progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, quant, prog, progressiveFirst(0xccc6, 0, 0, 0, 0)))
	if _, err := d.decode(&pool, 1, *dst, 9, 1, gfxBlock(progressiveContextBlock(1), first)); err != nil {
		t.Fatal(err)
	}
	upgrade := progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, quant, nil, progressiveUpgrade(255, true)))
	if _, err := d.decode(&pool, 1, *dst, 10, 2, gfxBlock(progressiveContextBlock(1), upgrade)); err != nil {
		t.Fatal("upgrade in another context", err)
	}
	if tile := d.store.surfaces[1].tiles[0]; tile.state.active || tile.state.refs != 2 {
		t.Fatal("shared state not adopted")
	}
}

// A region over tiles never received leaves the surface unchanged.
// Windows deletes the encoding context of a tile's first pass and then
// upgrades the tile in a new context.
func TestProgressiveUpgradeAfterContextDeletion(t *testing.T) {
	d := progressiveDecoder{}
	pool := rfxDecoder{}
	defer pool.close()
	defer d.close()
	dst := testBitmap(64, 64)
	quant := bytes.Repeat([]byte{0x11}, 5)
	prog := append([]byte{50}, bytes.Repeat([]byte{0x11}, 15)...)
	first := progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, quant, prog, progressiveFirst(0xccc6, 0, 0, 0, 0)))
	if _, err := d.decode(&pool, 1, *dst, 9, 1, gfxBlock(progressiveContextBlock(1), first)); err != nil {
		t.Fatal(err)
	}
	if err := d.store.deleteContext(1, 9); err != nil {
		t.Fatal(err)
	}
	upgrade := progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, quant, nil, progressiveUpgrade(255, true)))
	if _, err := d.decode(&pool, 1, *dst, 10, 2, gfxBlock(progressiveContextBlock(1), upgrade)); err != nil {
		t.Fatal("upgrade after deleting the first pass's context", err)
	}
}

func TestProgressiveRegionWithoutTilesKeepsSurface(t *testing.T) {
	d := progressiveDecoder{}
	pool := rfxDecoder{}
	defer pool.close()
	defer d.close()
	dst := testBitmap(64, 64)
	before := bytes.Clone(dst.pix)
	if _, err := d.decode(&pool, 1, *dst, 1, 1, progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, nil, nil))); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dst.pix, before) {
		t.Fatal("surface changed")
	}
}

func TestProgressiveSteadyStateAllocs(t *testing.T) {
	d := progressiveDecoder{}
	pool := rfxDecoder{}
	defer pool.close()
	defer d.close()
	dst := testBitmap(64, 64)
	data := progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, bytes.Repeat([]byte{0x11}, 5), nil, progressiveFirst(0xccc5, 0, 0, 0, 255)))
	if n := testing.AllocsPerRun(100, func() {
		if _, err := d.decode(&pool, 1, *dst, 1, 1, data); err != nil {
			panic(err)
		}
	}); n != 0 {
		t.Fatal("Progressive allocations", n)
	}
}

func TestProgressiveMalformedAndIgnoredOutOfFrameRegions(t *testing.T) {
	for _, data := range [][]byte{nil, {0, 0, 255, 255, 255, 255}, progressiveFrame(progressiveRegion(true, []image.Rectangle{image.Rect(0, 0, 65, 64)}, nil, nil)), progressiveFrame(progressiveRegion(true, []image.Rectangle{image.Rect(0, 0, 64, 64)}, bytes.Repeat([]byte{0x11}, 5), nil, progressiveFirst(0xccc5, 1, 0, 0, 255))), progressiveFrame(progressiveRegion(true, []image.Rectangle{image.Rect(0, 0, 64, 64)}, bytes.Repeat([]byte{0x11}, 5), nil, progressiveUpgrade(255, true)))} {
		d := progressiveDecoder{}
		pool := rfxDecoder{}
		dst := testBitmap(64, 64)
		if _, err := d.decode(&pool, 1, *dst, 1, 1, data); err == nil {
			t.Fatal("invalid Progressive stream accepted")
		}
		pool.close()
		d.close()
		if d.store.used != 0 {
			t.Fatal("failure leaked state budget")
		}
	}
	d := progressiveDecoder{}
	pool := rfxDecoder{}
	defer pool.close()
	defer d.close()
	dst := testBitmap(1, 1)
	before := bytes.Clone(dst.pix)
	if _, err := d.decode(&pool, 1, *dst, 1, 1, rfxBlock(0xccc4, []byte{255})); err != nil || !bytes.Equal(before, dst.pix) {
		t.Fatal("out-of-frame region should be ignored", err)
	}
}

func gfxWireProgressive(surface uint16, context uint32, data []byte) []byte {
	b := append(gfxWords(surface, gfxCodecProgressive), gfxDwords(context)...)
	b = append(b, gfxFormatXRGB)
	b = append(b, gfxDwords(uint32(len(data)))...)
	return gfxCommand(2, append(b, data...))
}

func TestProgressiveGFXAndResetLifecycle(t *testing.T) {
	g := newGFXEngine(Config{}, nil)
	defer g.close()
	stream := progressiveFrame(progressiveRegion(true, []image.Rectangle{image.Rect(0, 0, 64, 64)}, bytes.Repeat([]byte{0x11}, 5), nil, progressiveFirst(0xccc5, 0, 0, 0, 255)))
	dispatchOK(t, g, gfxConfirm(), gfxReset(64, 64), gfxCreate(1, 64, 64), gfxMap(1, 0, 0), gfxStart(1), gfxWireProgressive(1, 9, stream), gfxEnd(1))
	if !bytes.Equal(g.fb.Pix[:4], []byte{128, 128, 128, 255}) {
		t.Fatal("Progressive did not reach RGBA output")
	}
	used := g.progressive.store.used
	dispatchOK(t, g, gfxReset(64, 64))
	if g.progressive.store.used != used {
		t.Fatal("ResetGraphics discarded Progressive references")
	}
	dispatchOK(t, g, gfxCommand(3, append(gfxWords(1), gfxDwords(9)...)), gfxCommand(0xa, gfxWords(1)))
	if g.progressive.store.used != 0 {
		t.Fatal("surface deletion retained Progressive references")
	}
}

func BenchmarkProgressive1080p(b *testing.B) {
	d := progressiveDecoder{}
	pool := rfxDecoder{}
	defer pool.close()
	defer d.close()
	dst := testBitmap(1920, 1080)
	var tiles [][]byte
	for y := range 17 {
		for x := range 30 {
			tiles = append(tiles, progressiveFirst(0xccc5, uint16(x), uint16(y), 0, 255))
		}
	}
	data := progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, bytes.Repeat([]byte{0x66}, 5), nil, tiles...))
	if _, err := d.decode(&pool, 1, *dst, 1, 1, data); err != nil {
		b.Fatal(err)
	}
	// Warm every worker and per-P scheduler wait-node cache before the
	// steady-state measurement. One frame may not schedule every worker.
	for range 32 {
		if _, err := d.decode(&pool, 1, *dst, 1, 1, data); err != nil {
			b.Fatal(err)
		}
	}
	b.SetBytes(int64(len(dst.pix)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := d.decode(&pool, 1, *dst, 1, 1, data); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzProgressive(f *testing.F) {
	f.Add(progressiveFrame(progressiveRegion(true, []image.Rectangle{image.Rect(0, 0, 64, 64)}, bytes.Repeat([]byte{0x11}, 5), nil, progressiveFirst(0xccc5, 0, 0, 0, 255))))
	f.Fuzz(func(t *testing.T, data []byte) {
		d := progressiveDecoder{}
		pool := rfxDecoder{}
		defer pool.close()
		defer d.close()
		dst := testBitmap(64, 64)
		d.store.limit = 1 << 20
		_, _ = d.decode(&pool, 1, *dst, 1, 1, data)
	})
}

func TestProgressiveTileLengthsAreExact(t *testing.T) {
	data := progressiveFirst(0xccc5, 0, 0, 0, 255)
	for _, mutation := range []func([]byte){func(b []byte) { binary.LittleEndian.PutUint16(b[14:], 65535) }, func(b []byte) { b[6] = 7 }, func(b []byte) { b[7] = 7 }} {
		bad := bytes.Clone(data)
		mutation(bad)
		d := progressiveDecoder{}
		pool := rfxDecoder{}
		dst := testBitmap(64, 64)
		_, err := d.decode(&pool, 1, *dst, 1, 1, progressiveFrame(progressiveRegion(true, []image.Rectangle{dst.bounds()}, bytes.Repeat([]byte{0x11}, 5), nil, bad)))
		pool.close()
		d.close()
		if err == nil {
			t.Fatal("invalid tile fields accepted")
		}
	}
}
