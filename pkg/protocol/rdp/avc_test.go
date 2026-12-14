package rdp

import (
	"bytes"
	"errors"
	"image"
	"testing"

	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/media/video"
)

type fakeAVCBackend struct {
	w, h                                              int
	pixels                                            [32][]byte
	refs                                              [32]int
	next, decoded, copied, created, closed, cpuFrames int
	copyError                                         error
	failDecode                                        int // next Decodes that fail, as an invalidated VideoToolbox session does
	cpuOnly                                           bool
}

func newFakeAVC(w, h int) *fakeAVCBackend {
	b := &fakeAVCBackend{w: w, h: h}
	for i := range b.pixels {
		b.pixels[i] = make([]byte, w*h*4)
	}
	return b
}
func (b *fakeAVCBackend) decoder(callback func(video.Frame)) (avcDecoder, error) {
	b.created++
	return &fakeAVCDecoder{b: b, callback: callback, cpu: true}, nil
}
func (b *fakeAVCBackend) retain(id uintptr) {
	if id != 0 {
		b.refs[id-1]++
	}
}
func (b *fakeAVCBackend) release(id uintptr) {
	if id != 0 {
		b.refs[id-1]--
		if b.refs[id-1] < 0 {
			panic("unbalanced native frame release")
		}
	}
}
func (b *fakeAVCBackend) copy(id uintptr, dst *gfxBitmap) error {
	if b.copyError != nil {
		return b.copyError
	}
	if id == 0 || b.refs[id-1] == 0 || dst.w > b.w || dst.h > b.h {
		return errAVC
	}
	b.copied++
	for y := range dst.h {
		copy(dst.pix[y*dst.w*4:][:(dst.w*4)], b.pixels[id-1][y*b.w*4:][:dst.w*4])
	}
	return nil
}
func (b *fakeAVCBackend) outstanding() int {
	n := 0
	for _, r := range b.refs {
		n += r
	}
	return n
}

type fakeAVCDecoder struct {
	b           *fakeAVCBackend
	callback    func(video.Frame)
	cpu, closed bool
}

func (d *fakeAVCDecoder) Decode(_ [][]byte) error {
	b := d.b
	if b.failDecode > 0 {
		b.failDecode--
		return errors.New("video: decode: -12903")
	}
	for tries := 0; b.refs[b.next] != 0; tries++ {
		if tries >= 32 {
			return errors.New("all fake native buffers retained")
		}
		b.next = (b.next + 1) % 32
	}
	at := b.next
	b.next = (b.next + 1) % 32
	b.decoded++
	for y := range b.h {
		for x := range b.w {
			i := (y*b.w + x) * 4
			b.pixels[at][i], b.pixels[at][i+1], b.pixels[at][i+2], b.pixels[at][i+3] = byte(b.decoded), byte(x), byte(y), 255
		}
	}
	f := video.Frame{W: b.w, H: b.h, Stride: b.w * 4, Buffer: uintptr(at + 1), Surface: uintptr(at + 100)}
	if b.cpuOnly {
		f.Buffer, f.Surface = 0, 0
	}
	if d.cpu {
		f.Pix = b.pixels[at]
		b.cpuFrames++
	}
	d.callback(f)
	return nil
}
func (d *fakeAVCDecoder) SetCPUFrames(on bool) { d.cpu = on }
func (d *fakeAVCDecoder) NativeSurfaces() bool { return !d.b.cpuOnly }
func (d *fakeAVCDecoder) Close() {
	if !d.closed {
		d.closed = true
		d.b.closed++
	}
}
func (d *fakeAVCDecoder) Status() video.DecoderStatus {
	return video.DecoderStatus{Codec: "H.264", HardwareKnown: true, Hardware: true}
}

func avcData(rects ...image.Rectangle) []byte {
	b := gfxDwords(uint32(len(rects)))
	for _, r := range rects {
		b = append(b, gfxWords(uint16(r.Min.X), uint16(r.Min.Y), uint16(r.Max.X), uint16(r.Max.Y))...)
	}
	b = append(b, make([]byte, len(rects)*2)...)
	return append(b, 0, 0, 1, 0x65, 1)
}

func fakeAVCEngine(t testing.TB, w, h, codedW, codedH int) (*gfxEngine, *fakeAVCBackend) {
	t.Helper()
	g := newGFXEngine(Config{AVC: true, OnUpdate: func(*frame.Framebuffer, []image.Rectangle) {}, OnVideoFrame: func(video.Frame) {}}, nil)
	b := newFakeAVC(codedW, codedH)
	g.avcBackend = b
	if err := g.dispatch(gfxBlock(gfxCommand(0x13, gfxDwords(gfxVersion81, 4, gfxSmallCache|gfxAVC420)), gfxReset(uint32(w), uint32(h)), gfxCreate(1, uint16(w), uint16(h)), gfxMap(1, 0, 0))); err != nil {
		t.Fatal(err)
	}
	return g, b
}

func avcFrame(t *testing.T, g *gfxEngine, id uint32, rects ...image.Rectangle) {
	t.Helper()
	s, _ := g.surfaces.get(1)
	dispatchOK(t, g, gfxStart(id), gfxWire(1, gfxCodecAVC420, gfxFormatXRGB, s.bounds(), avcData(rects...)), gfxEnd(id))
}

func TestAVCNativeToCompositePreservesMaskedPixels(t *testing.T) {
	g, b := fakeAVCEngine(t, 4, 4, 4, 4)
	defer g.close()
	cpu, native := 0, 0
	g.cfg.OnUpdate = func(*frame.Framebuffer, []image.Rectangle) { cpu++ }
	g.cfg.OnVideoFrame = func(f video.Frame) {
		native++
		if f.W != 4 || f.H != 4 || f.SurfaceSize != image.Pt(4, 4) || len(f.Pix) != 0 {
			t.Fatal("native frame metadata")
		}
	}
	for id := uint32(1); id <= 31; id++ {
		avcFrame(t, g, id, image.Rect(0, 0, 4, 4))
	}
	if cpu != 29 || native != 2 || b.cpuFrames != 30 || b.outstanding() != 2 {
		t.Fatal("native transition", cpu, native, b.cpuFrames, b.outstanding())
	}
	dispatchOK(t, g, gfxStart(32), gfxFill(1, 0xff112233, image.Rect(1, 1, 2, 2)), gfxEnd(32))
	if !bytes.Equal(g.fb.Pix[:4], []byte{0, 0, 31, 255}) || !bytes.Equal(g.fb.Pix[20:24], []byte{0x11, 0x22, 0x33, 255}) {
		t.Fatal("native->CPU lost the baseline or fill", g.fb.Pix)
	}
	if native != 2 || cpu != 30 || b.copied != 2 || b.outstanding() != 1 {
		t.Fatal("composite transition", b.copied, b.outstanding())
	}
	for id := uint32(33); id < 63; id++ {
		avcFrame(t, g, id, image.Rect(0, 0, 1, 1))
	}
	if native != 2 || !bytes.Equal(g.fb.Pix[20:24], []byte{0x11, 0x22, 0x33, 255}) {
		t.Fatal("partial AVC overwrote non-AVC pixels or ignored coverage holes")
	}
	// Only a sustained run of individually complete pictures restores
	// native mode; historical partial masks cannot authorize it.
	for id := uint32(63); id < 93; id++ {
		avcFrame(t, g, id, image.Rect(0, 0, 4, 4))
	}
	if native != 3 {
		t.Fatal("full coverage did not restore native mode")
	}
	g.close()
	if b.outstanding() != 0 || b.closed != 1 {
		t.Fatal("native buffers/decoder leaked", b.outstanding(), b.closed)
	}
}

func TestAVCHardwareCPUFramesPreserveMixedGraphics(t *testing.T) {
	g, b := fakeAVCEngine(t, 4, 4, 4, 4)
	defer g.close()
	b.cpuOnly = true
	native := 0
	g.cfg.OnVideoFrame = func(video.Frame) { native++ }
	for id := uint32(1); id <= 31; id++ {
		avcFrame(t, g, id, image.Rect(0, 0, 4, 4))
	}
	dispatchOK(t, g, gfxStart(32), gfxFill(1, 0xff112233, image.Rect(1, 1, 3, 3)), gfxEnd(32))
	avcFrame(t, g, 33, image.Rect(0, 0, 1, 1))
	if !bytes.Equal(g.fb.Pix[20:24], []byte{0x11, 0x22, 0x33, 255}) {
		t.Fatal("CPU-backed hardware frame overwrote outside its mask", g.fb.Pix)
	}
	if native != 0 || b.copied != 0 || b.outstanding() != 0 {
		t.Fatal("CPU frames used native-buffer ownership", native, b.copied, b.outstanding())
	}
	if b.cpuFrames != 32 {
		t.Fatalf("hardware decoder did not supply CPU frames: %d", b.cpuFrames)
	}
}

func TestAVCPartialUpdateAfterVideoPreservesOutsideMask(t *testing.T) {
	for _, rects := range [][]image.Rectangle{
		{image.Rect(1, 1, 3, 3)},                         // a hover highlight or tooltip
		{image.Rect(0, 0, 1, 4), image.Rect(2, 0, 4, 4)}, // full bounding box, one-column hole
	} {
		g, b := fakeAVCEngine(t, 4, 4, 4, 4)
		cpu, native := 0, 0
		g.cfg.OnUpdate = func(*frame.Framebuffer, []image.Rectangle) { cpu++ }
		g.cfg.OnVideoFrame = func(video.Frame) { native++ }
		for id := uint32(1); id <= 31; id++ {
			avcFrame(t, g, id, image.Rect(0, 0, 4, 4))
		}
		avcFrame(t, g, 32, rects...)
		if native != 2 || cpu != 30 {
			t.Fatalf("partial mask displayed a complete native picture: CPU=%d native=%d", cpu, native)
		}
		for y := range 4 {
			for x := range 4 {
				want := byte(31)
				for _, r := range rects {
					if image.Pt(x, y).In(r) {
						want = 32
					}
				}
				if got := g.fb.Pix[(y*4+x)*4+2]; got != want {
					t.Fatalf("pixel (%d,%d) changed outside the current mask: %d want %d", x, y, got, want)
				}
			}
		}
		g.close()
		if b.outstanding() != 0 {
			t.Fatal("masked transition retained native buffers")
		}
	}
}

func TestAVCMasksFromDifferentPicturesNeverEnableNativeOutput(t *testing.T) {
	g, _ := fakeAVCEngine(t, 4, 4, 4, 4)
	defer g.close()
	native := 0
	g.cfg.OnVideoFrame = func(video.Frame) { native++ }
	for id := uint32(1); id <= 60; id++ {
		x := int(id%2) * 2
		avcFrame(t, g, id, image.Rect(x, 0, x+2, 4))
	}
	if native != 0 {
		t.Fatalf("historical coverage exposed pixels outside the latest mask: %d native pictures", native)
	}
	for x, want := range []byte{60, 60, 59, 59} {
		if got := g.fb.Pix[x*4+2]; got != want {
			t.Fatalf("column %d: %d want %d", x, got, want)
		}
	}
}

func TestAVCDeletionRestoresLastSubmittedOutput(t *testing.T) {
	g, b := fakeAVCEngine(t, 4, 4, 4, 4)
	defer g.close()
	for id := uint32(1); id <= 30; id++ {
		avcFrame(t, g, id, image.Rect(0, 0, 4, 4))
	}
	// Decode a newer native picture, then delete its surface before it is
	// submitted. The output must retain picture 30, rather than picture 31
	// or the older CPU backing from picture 29.
	dispatchOK(t, g, gfxStart(31), gfxWire(1, gfxCodecAVC420, gfxFormatXRGB, image.Rect(0, 0, 4, 4), avcData(image.Rect(0, 0, 4, 4))), gfxCommand(0xa, gfxWords(1)), gfxEnd(31))
	if g.fb.Pix[2] != 30 || b.outstanding() != 0 || g.avcCount != 0 || b.closed != 1 {
		t.Fatal("deleted native surface corrupted prior output", g.fb.Pix, b.outstanding())
	}
}

func TestAVCNativeCacheReadAndOutputResize(t *testing.T) {
	g, b := fakeAVCEngine(t, 4, 4, 16, 16)
	defer g.close()
	var shown video.Frame
	g.cfg.OnVideoFrame = func(f video.Frame) { shown = f }
	for id := uint32(1); id <= 31; id++ {
		avcFrame(t, g, id, image.Rect(0, 0, 4, 4))
	}
	if shown.W != 4 || shown.H != 4 || shown.SurfaceSize != image.Pt(16, 16) {
		t.Fatal("coded padding leaked into logical desktop size", shown)
	}
	put := append(gfxWords(1), make([]byte, 8)...)
	put = append(put, gfxWords(1, 0, 0, 4, 4)...)
	dispatchOK(t, g, gfxStart(32), gfxCommand(6, put), gfxEnd(32))
	cached, err := g.cache.get(1)
	if err != nil || cached.pix[0] != 31 || !g.surfaces.items[1].avc.video || b.copied != 1 {
		t.Fatal("cache read used stale native pixels", err)
	}
	dispatchOK(t, g, gfxReset(8, 8), gfxStart(33), gfxEnd(33))
	if g.fb.W != 8 || g.fb.H != 8 || g.outputVideo.Buffer != 0 {
		t.Fatal("resize retained stale native output")
	}
	g.close()
	if b.outstanding() != 0 {
		t.Fatal("resized native frame leaked")
	}
}

func TestAVCCPUAndNativeSharePresentationSequence(t *testing.T) {
	g, b := fakeAVCEngine(t, 4, 4, 4, 4)
	defer g.close()
	f := manualFrameControl(100, func(frameAck, uint64) error { return nil })
	g.frames = f
	defer f.stop()
	callbacks := uint64(0)
	check := func() {
		if f.submitted.Load() != callbacks {
			t.Fatal("advanced sequence before callback returned")
		}
		callbacks++
	}
	g.cfg.OnUpdate = func(*frame.Framebuffer, []image.Rectangle) { check() }
	g.cfg.OnVideoFrame = func(video.Frame) { check() }
	for id := uint32(1); id <= 31; id++ {
		avcFrame(t, g, id, image.Rect(0, 0, 4, 4))
	}
	dispatchOK(t, g, gfxStart(32), gfxFill(1, 0xff000000, image.Rect(0, 0, 1, 1)), gfxEnd(32))
	if callbacks != 32 || f.submitted.Load() != 32 || b.cpuFrames != 30 {
		t.Fatal("mode changes reset or split the presentation sequence")
	}
}

func TestAVCMetadataCoverageAndInvalidFrames(t *testing.T) {
	var p pixelCoverage
	p.init(65, 3)
	p.mark(image.Rect(0, 0, 32, 3))
	p.mark(image.Rect(33, 0, 65, 3))
	if p.covered != 192 {
		t.Fatal("coverage failed to preserve a one-pixel-wide hole", p.covered)
	}
	p.mark(image.Rect(32, 0, 33, 3))
	p.mark(image.Rect(0, 0, 65, 3))
	if p.covered != 195 {
		t.Fatal("overlapping coverage double counted pixels")
	}
	p.reset()
	if p.covered != 0 {
		t.Fatal("coverage reset")
	}
	for _, data := range [][]byte{nil, gfxDwords(0xffffffff), gfxDwords(0), avcData(image.Rect(0, 0, 5, 4)), avcData(image.Rectangle{Min: image.Pt(2, 1), Max: image.Pt(1, 2)})} {
		if _, err := parseAVC(data, image.Rect(0, 0, 4, 4), image.Rect(0, 0, 4, 4)); err == nil {
			t.Fatal("invalid AVC metadata accepted")
		}
	}
	g, b := fakeAVCEngine(t, 4, 4, 17, 4)
	if g.dispatch(gfxBlock(gfxStart(1), gfxWire(1, gfxCodecAVC420, gfxFormatXRGB, image.Rect(0, 0, 4, 4), avcData(image.Rect(0, 0, 4, 4))))) == nil {
		t.Fatal("oversized decoded image accepted")
	}
	g.close()
	if b.outstanding() != 0 {
		t.Fatal("invalid native image retained")
	}
}

func TestAVCCopyFailureStopsGraphicsAndReleasesFrames(t *testing.T) {
	g, b := fakeAVCEngine(t, 4, 4, 4, 4)
	for id := uint32(1); id <= 31; id++ {
		avcFrame(t, g, id, image.Rect(0, 0, 4, 4))
	}
	b.copyError = errors.New("native map failed")
	if err := g.dispatch(gfxBlock(gfxStart(32), gfxFill(1, 0, image.Rect(0, 0, 1, 1)))); !errors.Is(err, b.copyError) || !g.failed {
		t.Fatal("native copy failure ignored", err)
	}
	g.close()
	if b.outstanding() != 0 {
		t.Fatal("failure retained native buffers")
	}
}

func BenchmarkAVCMetadata(b *testing.B) {
	data := avcData(image.Rect(0, 0, 1920, 1080))
	bounds := image.Rect(0, 0, 1920, 1080)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := parseAVC(data, bounds, bounds); err != nil {
			b.Fatal(err)
		}
	}
}

func TestAVCNativeDecoderBudget(t *testing.T) {
	g, b := fakeAVCEngine(t, 4, 4, 4, 4)
	dispatchOK(t, g, gfxStart(1))
	for id := uint16(1); id <= 17; id++ {
		if id > 1 {
			dispatchOK(t, g, gfxCreate(id, 4, 4))
		}
		err := g.dispatch(gfxWire(id, gfxCodecAVC420, gfxFormatXRGB, image.Rect(0, 0, 4, 4), avcData(image.Rect(0, 0, 4, 4))))
		if id <= 16 && err != nil {
			t.Fatal(id, err)
		}
		if id == 17 && err == nil {
			t.Fatal("native decoder budget not enforced")
		}
	}
	g.close()
	if b.created != 16 || b.closed != 16 || b.outstanding() != 0 {
		t.Fatal(b.created, b.closed, b.outstanding())
	}
}

func BenchmarkAVCRegionCopy(b *testing.B) {
	s := &gfxSurface{gfxBitmap: gfxBitmap{w: 1920, h: 1080, pix: make([]byte, 1920*1080*4)}}
	p, err := parseAVC(avcData(image.Rect(0, 0, 1920, 1080)), s.bounds(), s.bounds())
	if err != nil {
		b.Fatal(err)
	}
	a := surfaceAVC{surface: s, backend: &fakeAVCBackend{}, pending: p}
	f := video.Frame{W: 1920, H: 1080, Stride: 1920 * 4, Pix: make([]byte, 1920*1080*4), Buffer: 1, Surface: 1}
	b.ReportAllocs()
	b.SetBytes(int64(len(f.Pix)))
	for b.Loop() {
		a.got = false
		a.onFrame(f)
		if a.callbackErr != nil {
			b.Fatal(a.callbackErr)
		}
	}
}

func FuzzAVCMetadata(f *testing.F) {
	f.Add(avcData(image.Rect(0, 0, 16, 16)))
	f.Fuzz(func(t *testing.T, data []byte) {
		bounds := image.Rect(0, 0, 16, 16)
		p, err := parseAVC(data, bounds, bounds)
		if err == nil && (len(p.rects)%8 != 0 || len(p.bitstream) == 0 || !p.dirty.Empty() && !p.dirty.In(bounds)) {
			t.Fatal("AVC bounds")
		}
	})
}

func avcFrameNAL(t *testing.T, g *gfxEngine, id uint32, nal byte) {
	t.Helper()
	s, _ := g.surfaces.get(1)
	data := avcData(s.bounds())
	data[len(data)-2] = nal
	dispatchOK(t, g, gfxStart(id), gfxWire(1, gfxCodecAVC420, gfxFormatXRGB, s.bounds(), data), gfxEnd(id))
}

// A failed decoder is replaced, P pictures wait for the next IDR, and the
// session survives; only repeated failures end it.
func TestAVCDecoderFailureRecovers(t *testing.T) {
	g, b := fakeAVCEngine(t, 4, 4, 4, 4)
	defer g.close()
	refreshes := 0
	g.refresh = func() { refreshes++ }
	avcFrameNAL(t, g, 1, 0x65)
	b.failDecode = 1
	avcFrameNAL(t, g, 2, 0x65)
	if b.created != 2 || refreshes != 1 {
		t.Fatalf("decoder not replaced: created=%d refreshes=%d", b.created, refreshes)
	}
	decoded := b.decoded
	avcFrameNAL(t, g, 3, 0x41) // P picture: skipped
	if b.decoded != decoded {
		t.Fatal("decoded a P picture without its references")
	}
	avcFrameNAL(t, g, 4, 0x65) // IDR: decoding resumes
	if b.decoded != decoded+1 {
		t.Fatal("IDR did not resume decoding")
	}
	b.failDecode = maxAVCFailures
	for i := uint32(0); i < maxAVCFailures-1; i++ {
		avcFrameNAL(t, g, 10+i, 0x65)
	}
	s, _ := g.surfaces.get(1)
	data := avcData(s.bounds())
	b.failDecode = 1
	if err := g.dispatch(gfxBlock(gfxStart(30), gfxWire(1, gfxCodecAVC420, gfxFormatXRGB, s.bounds(), data), gfxEnd(30))); err == nil {
		t.Fatal("endless decoder failures did not end the session")
	}
}
