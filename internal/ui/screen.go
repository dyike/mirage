package ui

import (
	"image"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/clipboard"
	"github.com/dyike/keel/gio/io/event"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/transfer"
	"github.com/dyike/keel/gio/op"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/core"

	"github.com/dyike/mirage/internal/rfb"
	"github.com/dyike/mirage/internal/session"
	"github.com/dyike/mirage/internal/video"
)

// tileSize is the side of one texture. Smaller tiles upload less when a
// change touches a corner; larger ones mean fewer draw calls. 256² keeps a
// 5K screen at ~240 tiles.
const tileSize = 256

// screen shows the remote framebuffer and turns local input into RFB events.
//
// Pixels live in three places, each once: the client's framebuffer, one
// resident image per tile, and the texture Gio keeps for each tile. The
// reader goroutine only records which tile areas changed (commit). At the
// start of a frame, under the frame lock, drain copies those areas from the
// framebuffer into the tile images and marks them changed; Gio then uploads
// just those areas while rendering the same frame. Tile images are written
// only in drain, before Gio reads them in that frame, so nothing races.
type screen struct {
	// fbLock is session.Callbacks.FramebufferLock: held by the decoder while it
	// writes pixels, and by drain while it copies them out.
	fbLock sync.Mutex

	mu        sync.Mutex
	fb        *rfb.Framebuffer  // guarded by mu; pixels by fbLock
	w, h      int               // remote size as of the last commit, guarded by mu
	gen       int               // bumped on resize, guarded by mu
	dirty     []image.Rectangle // per tile, framebuffer coordinates, guarded by mu
	posted    bool              // a drain is queued, guarded by mu
	frames    int               // updates committed, guarded by mu
	lastVideo bool

	// The media stream's pictures, drawn from the decoder's IOSurface. The
	// last three buffers stay retained, as paint.Surface requires; vids and
	// the size are guarded by mu.
	surf       paint.Surface
	surfOp     paint.ImageOp
	vids       [3]uintptr
	vidW, vidH int
	vidPosted  bool
	video      bool // frame lock: draw the surface instead of the tiles

	// Frame-lock state.
	uiGen    int
	uiW, uiH int
	cols     int
	tiles    []tileImage
	spare    []image.Rectangle // drain's copy of dirty, reused

	input    inputSink
	keys     keyState
	buttons  uint8
	scroll   f32.Point
	origin   f32.Point
	scale    float32
	viewMode displayMode
	zoom     float32
	pan      f32.Point
	viewSize image.Point
	lastSent image.Point

	// Local cursor, from the Cursor pseudo-encoding.
	cursor       paint.ImageOp
	cursorHot    image.Point
	hasCursor    bool
	pointerIn    bool
	pointerAt    f32.Point
	touchPointer bool // the visible pointer is controlled by a touch gesture

	// Touch input and the on-screen keyboard (touch.go).
	mode            pointerMode
	touch           touchState
	keyboard        bool // the on-screen keyboard should be up
	kbdPending      bool // keyboard state changed; applied in Layout
	refocusing      bool
	textEvents      bool
	focused         bool
	keyboardCapture func(bool)
	latch           map[uint32]bool

	// Keep the iPad desktop at its original scale when UIKit reduces the
	// visible area for the keyboard. Only the vertical viewport scrolls.
	keyboardPanning   bool
	keyboardView      image.Point
	keyboardVisible   image.Point
	keyboardOffset    float32
	keyboardInset     int
	keyboardLastInset int
	keyboardScroll    keyboardScrollDrag
	keyboardTopInset  int // keep the input point below the floating toolbar

	// Clipboard. lastClip is the text most recently exchanged in either
	// direction, so a value is not echoed back to where it came from.
	clipOut   *string // remote text waiting to be written locally
	lastClip  string
	clipboard bool
}

type tileImage struct {
	op  paint.ImageOp // mutable: updated in place, uploaded by area
	img *image.RGBA
	at  image.Point // framebuffer position of the image's top-left pixel
}

// newScreen makes a screen; connect it to a client with attach before Run.
func newScreen() *screen {
	mobile := runtime.GOOS == "ios" || runtime.GOOS == "android"
	s := &screen{clipboard: true, textEvents: mobile, touchPointer: mobile, keyboardPanning: runtime.GOOS == "ios"}
	s.surfOp = paint.NewSurfaceOp(&s.surf)
	return s
}

// videoFrame runs on the decoder's thread for each media picture.
func (s *screen) videoFrame(f video.Frame) {
	video.RetainBuffer(f.Buffer)
	s.mu.Lock()
	old := s.vids[2]
	s.vids = [3]uintptr{f.Buffer, s.vids[0], s.vids[1]}
	s.surf.Set(f.Surface, image.Pt(f.W, f.H))
	s.vidW, s.vidH = f.W, f.H
	s.lastVideo = true
	s.frames++
	post := !s.vidPosted
	s.vidPosted = true
	s.mu.Unlock()
	video.ReleaseBuffer(old) // three pictures ago: no frame samples it now
	if post {
		core.Update(s.showVideo)
	}
}

// showVideo runs under the frame lock and switches drawing to the surface.
func (s *screen) showVideo() {
	s.mu.Lock()
	s.vidPosted = false
	w, h := s.vidW, s.vidH
	s.mu.Unlock()
	s.video, s.uiW, s.uiH = true, w, h
}

func (s *screen) attach(c *session.Client) { s.input = c.Input }

// commit runs on the RFB reader goroutine after each FramebufferUpdate. It
// only records the changed areas per tile, so it is cheap and never waits
// for the UI.
func (s *screen) commit(fb *rfb.Framebuffer, dirty []image.Rectangle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fb = fb
	s.lastVideo = false
	cols := (fb.W + tileSize - 1) / tileSize
	rows := (fb.H + tileSize - 1) / tileSize
	if fb.W != s.w || fb.H != s.h {
		s.w, s.h = fb.W, fb.H
		s.gen++
		s.dirty = make([]image.Rectangle, cols*rows) // drain copies everything on a new gen
	}
	bounds := fb.Bounds()
	for _, d := range dirty {
		// Tiles carry a one-pixel gutter of their neighbours (see draw), so
		// a change next to a tile edge also stales the neighbour.
		d = d.Inset(-1).Intersect(bounds)
		for ty := d.Min.Y / tileSize; ty <= (d.Max.Y-1)/tileSize; ty++ {
			for tx := d.Min.X / tileSize; tx <= (d.Max.X-1)/tileSize; tx++ {
				idx := ty*cols + tx
				s.dirty[idx] = s.dirty[idx].Union(d.Intersect(tileRect(idx, cols, bounds)))
			}
		}
	}
	s.frames++
	if !s.posted {
		s.posted = true
		core.Update(s.drain)
	}
}

// tileRect is tile idx's area plus a one-pixel gutter, clipped to bounds.
func tileRect(idx, cols int, bounds image.Rectangle) image.Rectangle {
	x, y := idx%cols*tileSize, idx/cols*tileSize
	return image.Rect(x, y, x+tileSize, y+tileSize).Inset(-1).Intersect(bounds)
}

// drain runs under the frame lock at the start of a frame and copies changed
// areas into the tile images.
func (s *screen) drain() {
	if !s.fbLock.TryLock() {
		// The decoder is writing a rectangle: try again next frame rather
		// than stall this one.
		core.Update(s.drain)
		return
	}
	defer s.fbLock.Unlock()
	s.mu.Lock()
	s.posted = false
	fb, gen := s.fb, s.gen
	if fb == nil || fb.W != s.w || fb.H != s.h {
		// The decoder resized the framebuffer but has not committed yet;
		// that commit queues another drain.
		s.mu.Unlock()
		return
	}
	n := len(s.dirty)
	s.spare, s.dirty = s.dirty, s.spare
	if cap(s.dirty) < n {
		s.dirty = make([]image.Rectangle, n)
	} else {
		s.dirty = s.dirty[:n]
		clear(s.dirty)
	}
	s.mu.Unlock()

	if s.video { // RFB pictures again: rebuild the tiles at their size
		s.video, s.uiGen = false, -1
	}
	if s.uiGen != gen {
		s.uiGen, s.uiW, s.uiH = gen, fb.W, fb.H
		s.cols = (fb.W + tileSize - 1) / tileSize
		rows := (fb.H + tileSize - 1) / tileSize
		s.tiles = make([]tileImage, s.cols*rows)
		bounds := fb.Bounds()
		for idx := range s.tiles {
			r := tileRect(idx, s.cols, bounds)
			img := image.NewRGBA(image.Rectangle{Max: r.Size()})
			s.tiles[idx] = tileImage{op: paint.NewMutableImageOp(img), img: img, at: r.Min}
			copyRect(img, fb, r, r.Min)
		}
		return
	}
	for idx, r := range s.spare {
		if r.Empty() || idx >= len(s.tiles) {
			continue
		}
		t := &s.tiles[idx]
		copyRect(t.img, fb, r, t.at)
		t.op.Invalidate(r.Sub(t.at))
	}
}

// copyRect copies framebuffer area r into img, whose pixel (0,0) is
// framebuffer pixel at.
func copyRect(img *image.RGBA, fb *rfb.Framebuffer, r image.Rectangle, at image.Point) {
	w := r.Dx() * 4
	for y := r.Min.Y; y < r.Max.Y; y++ {
		src := (y*fb.W + r.Min.X) * 4
		dst := img.PixOffset(r.Min.X-at.X, y-at.Y)
		copy(img.Pix[dst:dst+w], fb.Pix[src:src+w])
	}
}

// setCursor runs under the frame lock.
func (s *screen) setCursor(img *image.RGBA, hotspot image.Point) {
	bounds := cursorOpaqueBounds(img)
	s.hasCursor = !bounds.Empty()
	if !s.hasCursor {
		s.cursor, s.cursorHot = paint.ImageOp{}, image.Point{}
		return
	}
	// Drop transparent padding before choosing the pointer's readable size.
	// Normalize the subimage coordinates, preserving the original hotspot.
	cropped := *img.SubImage(bounds).(*image.RGBA)
	cropped.Rect = image.Rectangle{Max: bounds.Size()}
	s.cursor = paint.NewImageOp(&cropped)
	s.cursorHot = hotspot.Sub(bounds.Min)
}

// remoteClipboard runs under the frame lock with text the server copied.
func (s *screen) remoteClipboard(text string) {
	if text == s.lastClip {
		return
	}
	s.lastClip = text
	s.clipOut = &text
}

// Layout draws the framebuffer fitted into the available space (never
// enlarged, so a small remote screen stays sharp) and handles input.
func (s *screen) Layout(gtx core.C) core.D {
	size := gtx.Constraints.Max
	s.transform(size)
	// el also calls Layout to measure, with input disabled: commands there
	// are dropped, so wait for the painting pass.
	if s.clipOut != nil && gtx.Source.Enabled() {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(*s.clipOut))})
		s.clipOut = nil
	}

	area := clip.Rect{Max: size}.Push(gtx.Ops)
	paint.FillShape(gtx.Ops, black, clip.Rect{Max: size}.Op())
	event.Op(gtx.Ops, s)
	if s.hasCursor || s.usingTouchPointer() {
		pointer.CursorNone.Add(gtx.Ops) // the remote cursor is drawn below
	} else {
		pointer.CursorCrosshair.Add(gtx.Ops)
	}
	s.handleInput(gtx)
	s.applyKeyboard(gtx)
	if s.keyboardCapture != nil && gtx.Source.Enabled() {
		s.keyboardCapture(!s.textEvents && (s.focused || s.refocusing))
	}
	s.draw(gtx)
	s.drawCursor(gtx)
	s.drawKeyboardScroll(gtx)
	area.Pop()
	return core.D{Size: size}
}

func (s *screen) draw(gtx core.C) {
	if s.scale == 0 {
		return
	}
	// Tiles change often: skip mipmaps unless the screen is shrunk enough
	// to alias without them. Metal regenerates mipmaps on the GPU.
	filter := paint.FilterLinearNoMipmap
	switch {
	case s.scale == 1:
		filter = paint.FilterNearest
	case s.scale < 0.5:
		filter = paint.FilterLinear
	}
	if s.video {
		f := paint.FilterLinearNoMipmap
		if s.scale == 1 {
			f = paint.FilterNearest
		}
		s.paintImage(gtx, s.surfOp, s.origin, f)
		return
	}
	for _, t := range s.tiles {
		if t.img == nil {
			continue
		}
		// Each tile includes its neighbours' edge pixels and is drawn
		// overlapping them. Linear filtering then samples real neighbours at
		// tile borders, and antialiased tile edges fall on pixels a
		// neighbour paints with the same colours, so no seams appear.
		pos := s.origin.Add(f32.Pt(float32(t.at.X), float32(t.at.Y)).Mul(s.scale))
		s.paintImage(gtx, t.op, pos, filter)
	}
}

// drawCursor paints at the actual input hotspot, without a server round trip.
func (s *screen) drawCursor(gtx core.C) {
	if !s.pointerIn || s.scale == 0 {
		return
	}
	if !s.hasCursor {
		if s.usingTouchPointer() {
			s.drawTouchPointer(gtx)
		}
		return
	}
	scale := s.cursorScale(gtx)
	hot := f32.Pt(float32(s.cursorHot.X), float32(s.cursorHot.Y)).Mul(scale)
	filter := paint.FilterLinear
	if scale == 1 {
		filter = paint.FilterNearest
	}
	s.paintImageScale(gtx, s.cursor, s.pointerAt.Sub(hot), scale, filter)
}

func (s *screen) paintImage(gtx core.C, img paint.ImageOp, pos f32.Point, filter paint.ImageFilter) {
	s.paintImageScale(gtx, img, pos, s.scale, filter)
}

func (s *screen) paintImageScale(gtx core.C, img paint.ImageOp, pos f32.Point, scale float32, filter paint.ImageFilter) {
	tr := op.Affine(f32.AffineId().
		Scale(f32.Point{}, f32.Pt(scale, scale)).
		Offset(pos)).Push(gtx.Ops)
	cl := clip.Rect{Max: img.Size()}.Push(gtx.Ops)
	img.Filter = filter
	img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	cl.Pop()
	tr.Pop()
}

// remotePoint maps a widget-local position to framebuffer coordinates.
func (s *screen) remotePoint(p f32.Point) image.Point {
	if s.scale == 0 {
		return image.Point{}
	}
	q := p.Sub(s.origin).Div(s.scale)
	return image.Pt(
		max(0, min(s.uiW-1, int(q.X))),
		max(0, min(s.uiH-1, int(q.Y))))
}

func (s *screen) handleInput(gtx core.C) {
	const allMods = key.ModCtrl | key.ModCommand | key.ModShift | key.ModAlt | key.ModSuper
	lostFocus := false
	for {
		ev, ok := gtx.Event(
			pointer.Filter{
				Target:  s,
				Kinds:   pointer.Press | pointer.Release | pointer.Move | pointer.Drag | pointer.Scroll | pointer.Enter | pointer.Leave | pointer.Cancel,
				ScrollX: pointer.ScrollRange{Min: -1e6, Max: 1e6},
				ScrollY: pointer.ScrollRange{Min: -1e6, Max: 1e6},
			},
			key.FocusFilter{Target: s},
			key.Filter{Focus: s, Optional: allMods},
			// Tab and Shift-Tab move focus unless named explicitly.
			key.Filter{Focus: s, Name: key.NameTab, Optional: allMods},
			transfer.TargetFilter{Target: s, Type: "application/text"},
		)
		if !ok {
			break
		}
		switch ev := ev.(type) {
		case pointer.Event:
			if s.handleKeyboardScroll(gtx, ev) {
				continue
			}
			if ev.Source == pointer.Touch {
				s.touchEvent(gtx, ev)
			} else {
				s.pointer(gtx, ev)
			}
		case key.EditEvent:
			if s.textEvents {
				s.typeText(ev.Text)
			}
		case key.FocusEvent:
			if ev.Focus {
				lostFocus = false
				s.focused = true
				s.refocusing = false
				// Keel v0.3.5's iOS clipboard reader calls CFRelease on
				// nil when the pasteboard has no readable text. Do not
				// auto-read it on focus; remote-to-local sync still works.
				if s.clipboard && runtime.GOOS != "ios" {
					gtx.Execute(clipboard.ReadCmd{Tag: s})
				}
			} else {
				lostFocus = true
			}
		case key.Event:
			s.key(ev)
		case transfer.DataEvent:
			s.localClipboard(ev)
		}
	}
	if lostFocus && !s.refocusing {
		s.focused = false
		s.releaseAll()
	}
}

// localClipboard sends text copied on this device to the server, unless it
// is what the server itself last sent.
func (s *screen) localClipboard(ev transfer.DataEvent) {
	r := ev.Open()
	defer r.Close()
	if !s.clipboard {
		return
	}
	b, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		return
	}
	text := string(b)
	if text == "" || text == s.lastClip || !latin1(text) {
		// Classic RFB clipboard is Latin-1: sending CJK text would replace
		// the remote clipboard with question marks. UTF-8 needs the extended
		// clipboard extension.
		return
	}
	s.lastClip = text
	s.input.CutText(text)
}

func latin1(s string) bool {
	for _, r := range s {
		if r > 0xFF {
			return false
		}
	}
	return true
}

func (s *screen) pointer(gtx core.C, ev pointer.Event) {
	switch ev.Kind {
	case pointer.Enter, pointer.Move, pointer.Drag, pointer.Press, pointer.Release:
		s.touchPointer = false // a physical mouse owns the pointer until the next touch
		s.pointerIn, s.pointerAt = true, ev.Position
	case pointer.Leave:
		s.pointerIn = false
		return
	case pointer.Cancel:
		s.pointerIn = false
		if s.buttons != 0 {
			s.buttons = 0
			s.input.Pointer(0, s.lastSent, false)
		}
		return
	}
	pos := s.remotePoint(ev.Position)
	switch ev.Kind {
	case pointer.Enter:
		return
	case pointer.Press:
		// Clicking back into the window is when a viewer usually brings
		// text copied elsewhere, so offer the local clipboard then.
		s.refocusing = true
		gtx.Execute(key.FocusCmd{Tag: s})
		gtx.Execute(pointer.GrabCmd{Tag: s, ID: ev.PointerID})
		if s.clipboard {
			gtx.Execute(clipboard.ReadCmd{Tag: s})
		}
		s.buttons = buttonMask(ev.Buttons)
	case pointer.Release:
		s.buttons = buttonMask(ev.Buttons)
	case pointer.Scroll:
		s.wheel(gtx, ev.Scroll, pos)
		return
	}
	if ev.Kind == pointer.Move || ev.Kind == pointer.Drag {
		if pos == s.lastSent {
			return
		}
	}
	s.lastSent = pos
	s.input.Pointer(s.buttons, pos, ev.Kind == pointer.Move || ev.Kind == pointer.Drag)
}

func buttonMask(b pointer.Buttons) uint8 {
	var m uint8
	if b.Contain(pointer.ButtonPrimary) {
		m |= rfb.ButtonLeft
	}
	if b.Contain(pointer.ButtonSecondary) {
		m |= rfb.ButtonRight
	}
	if b.Contain(pointer.ButtonTertiary) {
		m |= rfb.ButtonMiddle
	}
	return m
}

// scrollStep is the local distance, in dp, that sends one RFB wheel click.
// macOS Screen Sharing scrolls only a little per click, so smooth scrolling
// needs many small clicks; MIRAGE_SCROLL_STEP overrides it for tuning.
var scrollStep = func() float32 {
	if v, err := strconv.ParseFloat(os.Getenv("MIRAGE_SCROLL_STEP"), 32); err == nil && v > 0 {
		return float32(v)
	}
	return 4
}()

// wheel turns smooth scroll deltas into RFB wheel clicks: one click per
// scrollStep of accumulated distance, keeping the remainder for later.
func (s *screen) wheel(gtx core.C, d f32.Point, pos image.Point) {
	if s.input.SmoothScroll() && s.scale > 0 {
		// One native scroll gesture per event, in remote pixels.
		delta := d.Mul(1 / s.scale)
		s.input.Scroll(pos, delta.X, delta.Y)
		return
	}
	step := float32(max(1, gtx.Dp(unit.Dp(scrollStep)))) // never 0: the loops below need progress
	s.scroll = s.scroll.Add(d)
	click := func(bit uint8) {
		s.input.Pointer(s.buttons|bit, pos, false)
		s.input.Pointer(s.buttons, pos, false)
	}
	for ; s.scroll.Y >= step; s.scroll.Y -= step {
		click(rfb.ButtonWheelDown)
	}
	for ; s.scroll.Y <= -step; s.scroll.Y += step {
		click(rfb.ButtonWheelUp)
	}
	for ; s.scroll.X >= step; s.scroll.X -= step {
		click(rfb.ButtonWheelRight)
	}
	for ; s.scroll.X <= -step; s.scroll.X += step {
		click(rfb.ButtonWheelLeft)
	}
}

func (s *screen) key(ev key.Event) {
	down := ev.State == key.Press
	sym, ok := s.keys.keysym(ev, down)
	if ok {
		s.input.Key(sym, down)
	}
}

// releaseAll lifts every key we pressed, so losing focus mid-chord does not
// leave a modifier stuck on the remote machine.
func (s *screen) releaseAll() {
	s.cancelTouch()
	if s.buttons != 0 {
		s.input.Pointer(0, s.lastSent, false)
		s.buttons = 0
	}
	s.releaseLatched()
	for _, sym := range s.keys.releaseAll() {
		s.input.Key(sym, false)
	}
}

func (s *screen) snapshot() image.Image {
	s.mu.Lock()
	buffer := s.vids[0]
	if !s.lastVideo {
		buffer = 0
	}
	video.RetainBuffer(buffer)
	s.mu.Unlock()
	if buffer != 0 {
		defer video.ReleaseBuffer(buffer)
		if img := video.Snapshot(buffer); img != nil {
			return img
		}
	}
	s.fbLock.Lock()
	defer s.fbLock.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fb == nil || s.fb.Bounds().Empty() {
		return nil
	}
	img := image.NewRGBA(s.fb.Bounds())
	copyRect(img, s.fb, img.Bounds(), img.Bounds().Min)
	return img
}

// stats returns committed update count; the toolbar shows it as a rate.
func (s *screen) stats() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frames
}

func (s *screen) close() {
	if s.input != nil {
		s.input.Close()
	}
	// The client has stopped, so no more pictures arrive; the surface goes
	// unused once the UI stops drawing this screen.
	s.mu.Lock()
	vids := s.vids
	s.vids = [3]uintptr{}
	s.mu.Unlock()
	core.Update(func() {
		for _, b := range vids {
			video.ReleaseBuffer(b)
		}
	})
}
