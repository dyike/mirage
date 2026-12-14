package rdp

import (
	"bytes"
	"encoding/binary"
	"image"
	"sync"
	"testing"

	"github.com/dyike/mirage/pkg/media/frame"
)

func gfxCommand(cmd uint16, body []byte) []byte {
	return append(appendGFXHeader(nil, cmd, uint32(len(body)+8)), body...)
}
func gfxWords(v ...uint16) []byte {
	var b []byte
	for _, n := range v {
		b = binary.LittleEndian.AppendUint16(b, n)
	}
	return b
}
func gfxDwords(v ...uint32) []byte {
	var b []byte
	for _, n := range v {
		b = binary.LittleEndian.AppendUint32(b, n)
	}
	return b
}
func gfxConfirm() []byte { return gfxCommand(0x13, gfxDwords(gfxVersion81, 4, gfxSmallCache)) }
func gfxReset(w, h uint32) []byte {
	return gfxCommand(0xe, append(gfxDwords(w, h, 0), make([]byte, 320)...))
}
func gfxCreate(id, w, h uint16) []byte {
	return gfxCommand(9, append(gfxWords(id, w, h), gfxFormatARGB))
}
func gfxMap(id uint16, x, y uint32) []byte {
	return gfxCommand(0xf, append(gfxWords(id, 0), gfxDwords(x, y)...))
}
func gfxFill(id uint16, color uint32, rects ...image.Rectangle) []byte {
	b := append(gfxWords(id), gfxDwords(color)...)
	b = append(b, gfxWords(uint16(len(rects)))...)
	for _, r := range rects {
		b = append(b, gfxWords(uint16(r.Min.X), uint16(r.Min.Y), uint16(r.Max.X), uint16(r.Max.Y))...)
	}
	return gfxCommand(4, b)
}
func gfxStart(id uint32) []byte { return gfxCommand(0xb, gfxDwords(0, id)) }
func gfxEnd(id uint32) []byte   { return gfxCommand(0xc, gfxDwords(id)) }
func gfxWire(id, codec uint16, format byte, r image.Rectangle, data []byte) []byte {
	b := append(gfxWords(id, codec), format)
	b = append(b, gfxWords(uint16(r.Min.X), uint16(r.Min.Y), uint16(r.Max.X), uint16(r.Max.Y))...)
	b = append(b, gfxDwords(uint32(len(data)))...)
	return gfxCommand(1, append(b, data...))
}
func gfxBlock(pdus ...[]byte) []byte { return bytes.Join(pdus, nil) }
func dispatchOK(t *testing.T, g *gfxEngine, pdus ...[]byte) {
	t.Helper()
	if err := g.dispatch(gfxBlock(pdus...)); err != nil {
		t.Fatal(err)
	}
}

func TestGFXEndFrameComposesBeforeSubmissionAndACK(t *testing.T) {
	var lock sync.Mutex
	var events []ackEvent
	f := manualFrameControl(2, func(a frameAck, d uint64) error { events = append(events, ackEvent{ack: a, depth: d}); return nil })
	defer f.stop()
	updates := 0
	cfg := Config{FramebufferLock: &lock, OnPixels: func(_ *frame.Framebuffer, _ image.Rectangle) {
		if lock.TryLock() {
			lock.Unlock()
			t.Fatal("OnPixels without framebuffer lock")
		}
	}, OnUpdate: func(fb *frame.Framebuffer, dirty []image.Rectangle) {
		if !lock.TryLock() {
			t.Fatal("OnUpdate held framebuffer lock")
		}
		lock.Unlock()
		if f.submitted.Load() != uint64(updates) {
			t.Fatal("sequence advanced before callback returned")
		}
		updates++
		// The first submission also presents the black pixels cleared by
		// ResetGraphics outside the clipped mapped surface.
		if len(dirty) != 1 || dirty[0] != image.Rect(0, 0, 4, 3) || !bytes.Equal(fb.Pix[(1*4+1)*4:][:4], []byte{0x11, 0x22, 0x33, 255}) {
			t.Fatal("composition pixels/dirty", dirty)
		}
	}}
	g := newGFXEngine(cfg, f)
	defer g.close()
	dispatchOK(t, g, gfxConfirm(), gfxReset(4, 3), gfxCreate(7, 4, 4), gfxMap(7, 1, 1))
	first := gfxBlock(gfxStart(0xffffffff), gfxFill(7, 0x99112233, image.Rect(0, 0, 4, 4)), gfxEnd(0xffffffff))
	next := gfxStart(0)
	dispatchOK(t, g, first, next)
	if updates != 1 || f.submitted.Load() != 1 || len(events) != 1 || events[0].depth != uint64(len(next)) {
		t.Fatalf("submission/depth %+v %+v", f.stats(), events)
	}
	dispatchOK(t, g, gfxEnd(0)) // invisible frame: ACK, no new submission
	if updates != 1 || f.submitted.Load() != 1 || len(events) != 2 || events[1].ack != (frameAck{0, 2}) {
		t.Fatal("invisible EndFrame lost ACK or created submission")
	}
	dispatchOK(t, g, gfxReset(4, 3))
	if f.submitted.Load() != 1 {
		t.Fatal("ResetGraphics reset sequence")
	}
}

func TestGFXCacheResetAndSurfaceLifecycle(t *testing.T) {
	g := newGFXEngine(Config{}, nil)
	defer g.close()
	dispatchOK(t, g, gfxConfirm(), gfxReset(4, 4), gfxCreate(1, 2, 2), gfxCreate(2, 2, 2), gfxMap(2, 2, 2), gfxStart(1), gfxFill(1, 0xff123456, image.Rect(0, 0, 2, 2)))
	put := append(gfxWords(1), make([]byte, 8)...)
	put = append(put, gfxWords(4096, 0, 0, 2, 2)...)
	dispatchOK(t, g, gfxCommand(6, put), gfxEnd(1))
	if g.cache.used != 16 {
		t.Fatal("cache insertion")
	}
	dispatchOK(t, g, gfxReset(5, 5), gfxStart(2), gfxCommand(7, gfxWords(4096, 2, 1, 0, 0)), gfxEnd(2))
	if len(g.surfaces.items) != 2 || g.cache.used != 16 || !bytes.Equal(g.fb.Pix[(2*5+2)*4:][:4], []byte{0x12, 0x34, 0x56, 255}) {
		t.Fatal("ResetGraphics lost surfaces, cache or mapping")
	}
	dispatchOK(t, g, gfxCommand(8, gfxWords(4096)), gfxCommand(0xa, gfxWords(2)))
	if g.cache.used != 0 || g.surfaces.used != 16 || g.mapHead != nil || g.mapTail != nil {
		t.Fatal("evict/delete resources")
	}
	g.close()
	if g.surfaces.used != 0 || g.cache != nil || len(g.fb.Pix) != 0 || len(g.zg.history) != 0 {
		t.Fatal("close retained channel resources")
	}
	if g.dispatch(gfxStart(3)) == nil {
		t.Fatal("closed engine accepted graphics")
	}
}

func TestGFXCloseSnapshotsBeforeFramebufferRelease(t *testing.T) {
	var lock sync.Mutex
	var snapshot []byte
	calls := 0
	g := newGFXEngine(Config{FramebufferLock: &lock, OnSnapshot: func(fb *frame.Framebuffer) {
		calls++
		if lock.TryLock() {
			lock.Unlock()
			t.Fatal("OnSnapshot without framebuffer lock")
		}
		snapshot = bytes.Clone(fb.Pix)
	}}, nil)
	dispatchOK(t, g, gfxConfirm(), gfxReset(2, 2), gfxCreate(1, 2, 2), gfxMap(1, 0, 0),
		gfxStart(1), gfxFill(1, 0xff112233, image.Rect(0, 0, 2, 2)), gfxEnd(1))
	g.close()
	if calls != 1 || len(snapshot) != 2*2*4 || !bytes.Equal(snapshot[:4], []byte{0x11, 0x22, 0x33, 255}) {
		t.Fatalf("final snapshot calls=%d first=%v size=%d", calls, snapshot[:min(4, len(snapshot))], len(snapshot))
	}
	if len(g.fb.Pix) != 0 {
		t.Fatal("close retained framebuffer after snapshot")
	}
	g.close()
	if calls != 1 {
		t.Fatal("repeated close emitted another snapshot")
	}
}

func TestGFXRawPlanarAlphaAndSurfaceCopy(t *testing.T) {
	g := newGFXEngine(Config{}, nil)
	defer g.close()
	dispatchOK(t, g, gfxConfirm(), gfxReset(4, 2), gfxCreate(1, 4, 2), gfxMap(1, 0, 0), gfxStart(1))
	dispatchOK(t, g, gfxWire(1, gfxCodecRaw, gfxFormatARGB, image.Rect(0, 0, 1, 1), []byte{1, 2, 3, 4}))
	dispatchOK(t, g, gfxWire(1, gfxCodecPlanar, gfxFormatXRGB, image.Rect(1, 0, 2, 1), []byte{0, 1, 10, 20, 30}))
	dispatchOK(t, g, gfxWire(1, gfxCodecAlpha, gfxFormatARGB, image.Rect(1, 0, 2, 1), []byte{0x4c, 0x41, 0, 0, 77}))
	dispatchOK(t, g, gfxCommand(5, gfxWords(1, 1, 0, 0, 2, 1, 1, 1, 1)), gfxEnd(1))
	s, _ := g.surfaces.get(1)
	if !bytes.Equal(s.pix[:8], []byte{1, 2, 3, 4, 30, 20, 10, 77}) || !bytes.Equal(s.pix[(1*4+1)*4:][:8], s.pix[:8]) {
		t.Fatal("surface pixels", s.pix)
	}
	if !bytes.Equal(g.fb.Pix[:8], []byte{3, 2, 1, 255, 10, 20, 30, 255}) {
		t.Fatal("BGRA to shared RGBA", g.fb.Pix)
	}
}

func TestGFXRejectsMalformedOrUnnegotiatedCommands(t *testing.T) {
	for _, bad := range [][]byte{
		gfxCommand(9, nil), gfxCommand(4, []byte{1}), gfxCommand(5, []byte{1}), gfxCommand(6, []byte{1}), gfxCommand(7, []byte{1}), gfxCommand(8, nil), gfxCommand(0xa, nil), gfxCommand(0xb, nil), gfxEnd(2), gfxCommand(0xe, nil), gfxMap(1, 99, 0), gfxCommand(0x11, nil),
		gfxWire(1, gfxCodecRaw, gfxFormatARGB, image.Rect(0, 0, 2, 2), []byte{1}), gfxWire(1, 0xe, gfxFormatARGB, image.Rect(0, 0, 2, 2), nil), gfxWire(1, gfxCodecAVC420, gfxFormatARGB, image.Rect(0, 0, 2, 2), nil),
		gfxFill(1, 0, image.Rectangle{Min: image.Pt(2, 0), Max: image.Pt(1, 1)}), gfxFill(1, 0, image.Rect(0, 0, 3, 1)), gfxCommand(8, gfxWords(0)), gfxCommand(8, gfxWords(4097)), gfxCommand(8, gfxWords(1)),
	} {
		g := newGFXEngine(Config{}, nil)
		dispatchOK(t, g, gfxConfirm(), gfxReset(2, 2), gfxCreate(1, 2, 2), gfxStart(1))
		if g.dispatch(bad) == nil || !g.failed {
			t.Fatalf("accepted bad command %x", bad)
		}
		if g.dispatch(gfxEnd(1)) == nil {
			t.Fatal("resumed after corrupt command")
		}
		g.close()
	}
	g := newGFXEngine(Config{}, nil)
	defer g.close()
	if g.dispatch(gfxCreate(1, 2, 2)) == nil {
		t.Fatal("graphics before caps confirm")
	}
}

func TestGFXReceiveZGFXAndMalformedBlockIsAtomic(t *testing.T) {
	g := newGFXEngine(Config{}, nil)
	defer g.close()
	plain := gfxBlock(gfxConfirm(), gfxReset(2, 2), gfxCreate(1, 2, 2))
	if err := g.receive(append([]byte{0xe0, 4}, plain...)); err != nil {
		t.Fatal(err)
	}
	// A truncated trailing PDU must be detected before even executing the
	// first PDU; malformed framing must not create a partial logical frame.
	if g.dispatch(append(gfxStart(1), 1, 0, 0)) == nil || g.inFrame {
		t.Fatal("partially executed malformed block")
	}
}

func TestGFXDispatchSteadyStateAllocs(t *testing.T) {
	g := newGFXEngine(Config{OnUpdate: func(*frame.Framebuffer, []image.Rectangle) {}}, nil)
	defer g.close()
	dispatchOK(t, g, gfxConfirm(), gfxReset(16, 16), gfxCreate(1, 16, 16), gfxMap(1, 0, 0))
	block := gfxBlock(gfxStart(1), gfxFill(1, 0xff112233, image.Rect(0, 0, 16, 16)), gfxEnd(1))
	if n := testing.AllocsPerRun(100, func() {
		if g.dispatch(block) != nil {
			panic("dispatch")
		}
	}); n != 0 {
		t.Fatal("GFX dispatch/composition allocations", n)
	}
}

func BenchmarkGFXCompose(b *testing.B) {
	g := newGFXEngine(Config{OnUpdate: func(*frame.Framebuffer, []image.Rectangle) {}}, nil)
	defer g.close()
	if err := g.dispatch(gfxBlock(gfxConfirm(), gfxReset(1920, 1080), gfxCreate(1, 1920, 1080), gfxMap(1, 0, 0))); err != nil {
		b.Fatal(err)
	}
	block := gfxBlock(gfxStart(1), gfxFill(1, 0xff112233, image.Rect(0, 0, 1920, 1080)), gfxEnd(1))
	b.SetBytes(1920 * 1080 * 4)
	b.ReportAllocs()
	for b.Loop() {
		if err := g.dispatch(block); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzGFXDispatch(f *testing.F) {
	f.Add(gfxBlock(gfxStart(1), gfxFill(1, 0xff123456, image.Rect(0, 0, 4, 4)), gfxEnd(1)))
	f.Add(gfxCommand(7, gfxWords(1, 1, 1, 0, 0)))
	f.Fuzz(func(t *testing.T, data []byte) {
		g := newGFXEngine(Config{}, nil)
		// Set up a tiny bounded engine directly; fuzz command parsing without
		// allocating the negotiated 16 MB cache for each malformed input.
		g.neg.version, g.neg.flags = gfxVersion81, gfxSmallCache
		g.cache = &gfxCache{slots: make([]cacheBitmap, 5), limit: 256, free: make(map[int][][]byte)}
		g.surfaces.limit = 256
		g.fb.Resize(4, 4)
		_, _ = g.surfaces.create(1, 4, 4, gfxFormatARGB)
		// Restrict commands that allocate output buffers or full cache state;
		// other standalone tests cover their exact field lengths and budgets.
		for rest := data; len(rest) > 0; {
			p, tail, err := nextGFX(rest)
			if err != nil {
				return
			}
			if p.cmd == 0xe || p.cmd == 0x13 {
				return
			}
			rest = tail
		}
		_ = g.dispatch(data)
		g.close()
	})
}
