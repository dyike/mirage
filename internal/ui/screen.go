package ui

import (
	"image"
	"image/draw"
	"io"
	"math"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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

	"github.com/dyike/mirage/internal/inputtrace"
	"github.com/dyike/mirage/internal/mobilebackground"
	"github.com/dyike/mirage/internal/session"
	clipcontent "github.com/dyike/mirage/pkg/clip"
	"github.com/dyike/mirage/pkg/media/frame"
	"github.com/dyike/mirage/pkg/media/video"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

// screen shows the remote framebuffer and turns local input into RFB events.
//
// Pixels live in two places, each once: the client's framebuffer and the
// texture Gio keeps for each tile. Tiles are views into the framebuffer
// (shared image ops), not copies. The decoder writes a rectangle and marks
// the tiles it touches changed (pixels) while holding fbLock; Gio takes the
// same lock while it uploads changed areas during a frame, so it never reads
// a rectangle half written. commit then only queues a frame.
type screen struct {
	renderSuspended             atomic.Bool
	pendingCursorImage          *image.RGBA
	pendingCursorHot            image.Point
	cursorPending, cursorPosted bool
	// fbLock is session.Callbacks.FramebufferLock: held by the decoder while it
	// writes pixels and marks them changed, by Gio while it uploads tiles,
	// and by drain while it cuts tiles from the framebuffer.
	fbLock sync.Mutex

	mu                    sync.Mutex
	fb                    *frame.Framebuffer // guarded by mu; pixels by fbLock
	w, h                  int                // remote size as of the last commit, guarded by mu
	gen                   int                // bumped on resize, guarded by mu
	posted                bool               // a drain is queued, guarded by mu
	frames                int                // updates committed, guarded by mu
	sourceTime            frame.Timing       // source timestamp of the latest committed picture; mu
	drawnFrame            int                // latest committed picture included in a draw; mu
	drawnFrames           int                // distinct pictures drawn, excluding coalesced drops; mu
	frameDelay            time.Duration
	frameClockError       time.Duration
	frameDelayKnown       bool
	frameDelaySamples     [9]time.Duration
	frameDelayCount       int
	frameDelayNext        int
	frameDelaySmooth      time.Duration
	frameDelaySmoothKnown bool
	frameClockUnverified  bool // remote timestamp has no verified local clock mapping; mu
	lastVideo             bool
	final                 *image.RGBA // detached final framebuffer used for thumbnails
	ready                 bool        // latest mode/tiles prepared; guarded by mu

	// The decoder only replaces pendingVideo, which has never been sampled.
	// Layout publishes it to surf and rotates the last three displayed
	// buffers. A burst of decoded frames must not recycle a picture while
	// the renderer is still reading it. All ownership is guarded by mu.
	surf         paint.Surface
	surfOp       paint.ImageOp
	vids         [3]uintptr
	pendingVideo video.Frame
	vidW, vidH   int
	vidPosted    bool
	vidSurface   bool // latest callback carries a drawable surface; guarded by mu
	video        bool // frame lock: draw the surface instead of the tiles

	// Frame-lock state. tiles and tilesFB are also guarded by fbLock: the
	// decoder reads them in pixels.
	uiGen    int
	uiW, uiH int
	cols     int
	tiles    []tileImage
	tilesFB  image.Point // framebuffer size the tiles were cut from

	input                inputSink
	presentation         presentationTarget
	keys                 keyState
	buttons              uint8
	scroll               f32.Point
	origin               f32.Point
	scale                float32
	viewportTracePending bool
	viewMode             displayMode
	viewLocked           bool
	upscale              bool // Fit may enlarge a remote desktop to fill the view
	canvas               image.Point
	onCanvas             func(image.Point) // adaptive resolution: the desktop follows the view
	zoom                 float32
	pan                  f32.Point
	viewSize             image.Point
	lastSent             image.Point

	// Local cursor, from the Cursor pseudo-encoding.
	displayCrop            image.Rectangle // standard RFB viewport; input stays in full framebuffer coordinates
	cursor                 paint.ImageOp
	cursorHot              image.Point
	rejectBlackCursorBlock bool // standard VNC malformed capture workaround
	cursorFallback         bool
	respectCursorHidden    bool
	cursorHidden           bool
	hasCursor              bool
	pointerIn              bool
	pointerAt              f32.Point
	touchPointer           bool // the visible pointer is controlled by a touch gesture

	// Touch input and the on-screen keyboard (touch.go).
	mode                pointerMode
	touch               touchState
	glide               momentum // two-finger flick still scrolling
	wheelDistanceFactor float32  // protocol-specific discrete wheel sensitivity
	localMomentum       bool     // RDP: the remote has no momentum of its own
	keyboard            bool     // the on-screen keyboard should be up
	keyBarPinned        bool     // keep extension keys visible without the system keyboard
	kbdPending          bool     // keyboard state changed; applied in Layout
	refocusing          bool
	textEvents          bool
	windowsKeyboard     bool             // Reconcile modifiers on the Windows fallback key path.
	syncDesktopMods     bool             // Reconcile modifiers on desktop platforms (Linux/Windows/macOS).
	swapAltCommand      bool             // Map local Alt to remote Mac Command (and Super to Option).
	textInput           *remoteTextInput // Editable document for Android IME commits.
	focused             bool
	desktopFocusOnly    bool // Desktop capture requires an actual click/focus on the canvas.
	canvasPressed       bool
	keyboardCapture     func(bool)
	nativeKeys          map[uint32]uint32 // physical keysym to remote keysym sent on press
	latch               map[uint32]bool
	latchLocked         map[uint32]bool
	latchLastTap        map[uint32]time.Time

	// Keep the desktop at its original scale while the software keyboard or
	// extra key rows cover it; local panning reveals obscured content.
	unobscuredCanvas             image.Point
	keyboardPanning              bool
	keyboardView                 image.Point
	keyboardOffset               float32
	keyboardAnchor               f32.Point // last primary click in remote coordinates
	keyboardAnchorSet            bool
	dockReserve                  int // local dock space excluded from the widget, retained in desktop resolution requests
	keyboardFocusPadding         int
	keyboardLastBottom           float32
	keyboardBar, lastKeyboardBar image.Rectangle
	keyboardScroll               keyboardScrollDrag
	keyboardTopInset             int // keep the input point below the floating toolbar

	// Text selection by touch (selection.go).
	onThreeFingerEdit func(uint32)
	bubble            *selectionBubble // Copy and Paste offered after a selection
	haptic            func()           // a tap of the Taptic Engine, when the device has one

	// Clipboard. lastClip is the text most recently exchanged in either
	// direction, so a value is not echoed back to where it came from.
	clipOut         *string // remote text waiting to be written locally
	lastClip        string
	clipboard       bool
	manualClipboard bool // Android: receiving remote content must not show a system overlay.
	remoteClip      *clipcontent.Content
}

type tileImage struct {
	op  paint.ImageOp // shared: Gio reads img under fbLock
	img *image.RGBA   // a view into the framebuffer, not a copy
	at  image.Point   // framebuffer position of the tile's top-left pixel
}

type presentationTarget interface {
	PresentationSeq() (uint64, bool)
	FramesPresented(uint64)
}

// newScreen makes a screen; connect it to a client with attach before Run.
func newScreen() *screen {
	mobile := runtime.GOOS == "ios" || runtime.GOOS == "android"
	s := &screen{clipboard: true, textEvents: mobile, touchPointer: mobile, keyboardPanning: true, viewMode: displayFit}
	s.windowsKeyboard = runtime.GOOS == "windows"
	s.manualClipboard = runtime.GOOS == "android"
	if runtime.GOOS == "android" {
		s.textInput = &remoteTextInput{}
	}
	s.surfOp = paint.NewSurfaceOp(&s.surf)
	return s
}

// videoFrame runs on the decoder's thread for each media picture.
func (s *screen) videoFrame(f video.Frame) {
	if runtime.GOOS == "ios" && f.Buffer != 0 {
		mobilebackground.PushPictureInPictureBuffer(f.Buffer)
	}
	video.RetainBuffer(f.Buffer)
	s.mu.Lock()
	old := s.pendingVideo.Buffer
	f.Pix = nil // borrowed CPU pixels expire when the callback returns
	s.pendingVideo = f
	backing := f.SurfaceSize
	if backing == (image.Point{}) {
		backing = image.Pt(f.W, f.H)
	}
	s.vidW, s.vidH = f.W, f.H
	s.vidSurface = f.Surface != 0 && backing.X >= f.W && backing.Y >= f.H
	s.lastVideo = true
	s.ready = false
	s.frames++
	s.sourceTime = f.Timing
	post := !s.vidPosted && !s.renderSuspended.Load()
	if post {
		s.vidPosted = true
	}
	s.mu.Unlock()
	video.ReleaseBuffer(old) // superseded before any draw could sample it
	if post {
		core.Update(s.showVideo)
	}
}

// showVideo runs under the frame lock and switches drawing to the surface.
// The tiles go: undrawn, Gio drops their textures, and drain rebuilds them
// if RFB pictures come back.
func (s *screen) showVideo() {
	s.mu.Lock()
	if s.renderSuspended.Load() {
		s.vidPosted = false
		s.mu.Unlock()
		return
	}
	s.vidPosted = false
	if !s.lastVideo {
		s.mu.Unlock()
		return
	}
	w, h := s.vidW, s.vidH
	s.mu.Unlock()
	s.video, s.uiW, s.uiH = true, w, h
	s.fbLock.Lock() // the decoder reads the tiles
	s.tiles, s.tilesFB = nil, image.Point{}
	s.fbLock.Unlock()
	s.mu.Lock()
	s.ready = s.lastVideo && !s.vidPosted && s.vidSurface && s.vidW == w && s.vidH == h
	s.mu.Unlock()
}

func (s *screen) attach(c *session.Client) { s.input, s.presentation = c.Input, c }

// pixels runs on the RFB reader goroutine with fbLock held, right after the
// decoder wrote rectangle r, and marks r changed in every tile showing it.
func (s *screen) pixels(fb *frame.Framebuffer, r image.Rectangle) {
	if !s.tilesMatch(fb) {
		// No tiles, or tiles of an older size: drain cuts new ones, and
		// their textures start from the pixels as they are then.
		return
	}
	span := tileSpan(r, fb.Bounds())
	for ty := span.Min.Y; ty < span.Max.Y; ty++ {
		for tx := span.Min.X; tx < span.Max.X; tx++ {
			s.tiles[ty*s.cols+tx].op.Invalidate(r) // clips r to the tile
		}
	}
}

// tilesMatch is called with fbLock held. Equal dimensions do not guarantee
// equal backing storage: several server resizes can happen within one update.
func (s *screen) tilesMatch(fb *frame.Framebuffer) bool {
	return s.tilesFB == image.Pt(fb.W, fb.H) && len(s.tiles) > 0 &&
		len(fb.Pix) > 0 && &s.tiles[0].img.Pix[0] == &fb.Pix[0]
}

// tileSpan returns, in tile units, the tiles whose pixels include part of r.
// Tiles carry a one-pixel gutter of their neighbours (see draw), so a change
// next to a tile edge also stales the neighbour.
func tileSpan(r, bounds image.Rectangle) image.Rectangle {
	d := r.Inset(-1).Intersect(bounds)
	if d.Empty() {
		return image.Rectangle{}
	}
	return image.Rect(d.Min.X/tileSize, d.Min.Y/tileSize, (d.Max.X-1)/tileSize+1, (d.Max.Y-1)/tileSize+1)
}

// commit runs on the RFB reader goroutine after each FramebufferUpdate. The
// changed areas were already marked in pixels; commit notes a resize and
// queues a frame, so it is cheap and never waits for the UI.
func (s *screen) commit(fb *frame.Framebuffer, _ []image.Rectangle) {
	if runtime.GOOS == "ios" && fb != nil {
		mobilebackground.PushPictureInPictureRGBA(fb.Pix, fb.W, fb.H, fb.W*4)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fb = fb
	s.final = nil
	s.lastVideo = false
	s.ready = false
	if fb.W != s.w || fb.H != s.h {
		s.w, s.h = fb.W, fb.H
		s.gen++
	}
	s.frames++
	s.sourceTime = fb.Timing
	if !s.posted && !s.renderSuspended.Load() {
		s.posted = true
		core.Update(s.drain)
	}
}

// pushPiPSnapshot seeds the iOS PiP sample-buffer layer with the latest CPU
// framebuffer right before entering Picture-in-Picture (for VNC / non-video).
func (s *screen) pushPiPSnapshot() {
	if runtime.GOOS != "ios" || s == nil {
		return
	}
	s.fbLock.Lock()
	defer s.fbLock.Unlock()
	s.mu.Lock()
	fb := s.fb
	s.mu.Unlock()
	if fb != nil {
		mobilebackground.PushPictureInPictureRGBA(fb.Pix, fb.W, fb.H, fb.W*4)
	}
}

// captureFinal runs with fbLock held while RDP is releasing its graphics
// state. RDP owns fb and clears it before Run returns, so detach the pixels
// now for the thumbnail collected by App.dial after the session ends.
func (s *screen) captureFinal(fb *frame.Framebuffer) {
	if fb == nil || fb.Bounds().Empty() {
		return
	}
	s.mu.Lock()
	s.final = &image.RGBA{Pix: slices.Clone(fb.Pix), Stride: fb.W * 4, Rect: fb.Bounds()}
	s.mu.Unlock()
}

// tileRect is tile idx's area plus a one-pixel gutter, clipped to bounds.
func tileRect(idx, cols int, bounds image.Rectangle) image.Rectangle {
	x, y := idx%cols*tileSize, idx/cols*tileSize
	return image.Rect(x, y, x+tileSize, y+tileSize).Inset(-1).Intersect(bounds)
}

// drain runs under the frame lock at the start of a frame. Changed pixels
// need nothing here: Gio uploads them while drawing. drain only cuts new
// tiles from the framebuffer after a resize or a media stream.
func (s *screen) drain() {
	if s.renderSuspended.Load() {
		s.mu.Lock()
		s.posted = false
		s.mu.Unlock()
		return
	}
	if !s.fbLock.TryLock() {
		s.mu.Lock()
		s.ready = false
		s.mu.Unlock()
		// The decoder is writing a rectangle: try again next frame rather
		// than stall this one.
		core.Update(s.drain)
		return
	}
	defer s.fbLock.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.posted = false
	if s.lastVideo {
		// An older CPU commit may drain after a newer video callback was
		// coalesced into an already queued showVideo. Consume that stale
		// notification without switching back to the older CPU image.
		s.ready = s.video && !s.vidPosted && s.vidSurface && s.uiW == s.vidW && s.uiH == s.vidH
		return
	}
	s.ready = false
	fb, gen := s.fb, s.gen
	stale := fb == nil || fb.W != s.w || fb.H != s.h
	if stale {
		// The decoder resized the framebuffer but has not committed yet;
		// that commit queues another drain.
		return
	}

	if s.video { // RFB pictures again: rebuild the tiles at their size
		s.video, s.uiGen = false, -1
	}
	if s.uiGen == gen && s.tilesMatch(fb) {
		s.ready = len(s.tiles) > 0
		return
	}
	s.uiGen, s.uiW, s.uiH = gen, fb.W, fb.H
	s.cols = (fb.W + tileSize - 1) / tileSize
	rows := (fb.H + tileSize - 1) / tileSize
	s.tiles = make([]tileImage, s.cols*rows)
	bounds := fb.Bounds()
	whole := &image.RGBA{Pix: fb.Pix, Stride: fb.W * 4, Rect: bounds}
	for idx := range s.tiles {
		r := tileRect(idx, s.cols, bounds)
		img := whole.SubImage(r).(*image.RGBA)
		s.tiles[idx] = tileImage{op: paint.NewSharedImageOp(img, &s.fbLock), img: img, at: r.Min}
	}
	s.tilesFB = bounds.Size()
	s.ready = len(s.tiles) > 0
}

// setCursor runs under the frame lock.
func (s *screen) setCursor(img *image.RGBA, hotspot image.Point) {
	s.cursorFallback = s.rejectBlackCursorBlock && blackCursorBlock(img, hotspot)
	if s.cursorFallback {
		inputtrace.Printf("rejected solid black VNC cursor: %v hotspot=%v", img.Bounds(), hotspot)
		img = nil
	}
	bounds := cursorOpaqueBounds(img)
	inputtrace.Printf("cursor hotspot=%v opaque=%v", hotspot, bounds)
	s.hasCursor = !bounds.Empty()
	s.cursorHidden = s.respectCursorHidden && img != nil && bounds.Empty() && !s.cursorFallback
	if !s.hasCursor {
		s.cursor, s.cursorHot = paint.ImageOp{}, image.Point{}
		return
	}
	// Drop transparent padding before choosing the pointer's readable size.
	// Give the GPU tightly packed, immutable pixels, independent of the
	// server image's padded stride and backing storage.
	cropped := image.NewRGBA(image.Rectangle{Max: bounds.Size()})
	draw.Draw(cropped, cropped.Bounds(), img, bounds.Min, draw.Src)
	s.cursor = paint.NewImageOp(cropped)
	s.cursorHot = hotspot.Sub(bounds.Min)
	inputtrace.Cursor("texture", cropped, s.cursorHot, nil)
}

// remoteClipboard runs under the frame lock with text the server copied.
func (s *screen) remoteClipboard(text string) {
	if s.cacheRemoteClipboard(clipcontent.Content{MIME: clipcontent.Text, Data: []byte(text)}) {
		return
	}
	if text == s.lastClip {
		return
	}
	s.lastClip = text
	s.clipOut = &text
}

// Keep remote copies inside the session until the user exports one to the
// phone. Android displays an overlay for every system clipboard write.
func (s *screen) cacheRemoteClipboard(content clipcontent.Content) bool {
	if !s.manualClipboard {
		return false
	}
	if s.clipboard {
		owned := content.Clone()
		s.remoteClip = &owned
	}
	return true
}

// Layout draws the framebuffer with the selected viewport transform and
// handles input. New sessions fit the entire desktop in the viewport and only
// enlarge a small remote screen when upscale is set.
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
	if s.cursorHidden || s.hasCursor {
		pointer.CursorNone.Add(gtx.Ops) // the remote cursor is drawn below
	} else {
		pointer.CursorDefault.Add(gtx.Ops)
	}
	s.handleInput(gtx)
	s.glideTick(gtx)
	s.selectionTick(gtx)
	s.applyKeyboard(gtx)
	if s.keyboardCapture != nil && gtx.Source.Enabled() && !s.desktopFocusOnly {
		// Desktop capture constrains the local input method; on iPad it also
		// tells the UIKit hardware-key bridge when the remote surface owns
		// keyboard focus. Other mobile platforms provide a no-op capture.
		window := core.CurrentWindow()
		active := window == nil || window.Focused()
		s.keyboardCapture(active && (!s.textEvents || runtime.GOOS == "ios") && (s.focused || s.refocusing))
	}
	present, seq := s.presentationForDraw(gtx.Source.Enabled())
	frameID, sourceTime := s.frameForDraw(gtx.Source.Enabled())
	if s.draw(gtx) {
		s.recordFrameDraw(frameID, sourceTime, time.Now())
		if present != nil {
			present.FramesPresented(seq)
		}
	}
	s.drawCursor(gtx)
	s.drawHandles(gtx)
	s.drawMagnifier(gtx)
	s.drawKeyboardScroll(gtx)
	area.Pop()
	return core.D{Size: size}
}

func (s *screen) presentationForDraw(enabled bool) (presentationTarget, uint64) {
	if !enabled || s.presentation == nil {
		return nil, 0
	}
	// Capture the sequence first: callbacks for frames through this value
	// have all returned. A later callback may queue more work while drawing;
	// it cannot make us retire a newer logical frame by mistake.
	seq, ok := s.presentation.PresentationSeq()
	if !ok {
		return nil, 0
	}
	s.mu.Lock()
	ready := s.ready && !s.posted && !s.vidPosted
	s.mu.Unlock()
	if !ready {
		return nil, 0
	}
	return s.presentation, seq
}

func (s *screen) draw(gtx core.C) bool {
	if s.viewportTracePending && gtx.Source.Enabled() {
		s.traceViewport("paint")
		s.viewportTracePending = false
	}
	if s.scale == 0 {
		return false
	}
	if !s.displayCrop.Empty() {
		b := s.displayBounds()
		a := s.localPoint(f32.Pt(float32(b.Min.X), float32(b.Min.Y)))
		z := s.localPoint(f32.Pt(float32(b.Max.X), float32(b.Max.Y)))
		crop := clip.Rect(image.Rect(int(math.Ceil(float64(a.X))), int(math.Ceil(float64(a.Y))), int(math.Floor(float64(z.X))), int(math.Floor(float64(z.Y))))).Push(gtx.Ops)
		defer crop.Pop()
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
		s.mu.Lock()
		hasSurface := s.vidSurface && s.vidW > 0 && s.vidH > 0
		var old uintptr
		if hasSurface && gtx.Source.Enabled() && s.pendingVideo.W > 0 {
			f := s.pendingVideo
			if f.W != s.uiW || f.H != s.uiH {
				s.mu.Unlock()
				return false // showVideo has not prepared this resize yet
			}
			s.pendingVideo = video.Frame{}
			old = s.vids[2]
			s.vids = [3]uintptr{f.Buffer, s.vids[0], s.vids[1]}
			backing := f.SurfaceSize
			if backing == (image.Point{}) {
				backing = image.Pt(f.W, f.H)
			}
			s.surf.Set(f.Surface, backing)
		}
		s.mu.Unlock()
		video.ReleaseBuffer(old)
		if !hasSurface {
			return false
		}
		f := paint.FilterLinearNoMipmap
		if s.scale == 1 {
			f = paint.FilterNearest
		}
		s.paintImageClipped(gtx, s.surfOp, s.origin, s.scale, f, image.Pt(s.uiW, s.uiH))
		return true
	}
	var visibleRect image.Rectangle
	cull := s.viewSize.X > 0 && s.viewSize.Y > 0 && s.scale > 0
	if cull {
		minX := int(math.Floor(float64(-s.origin.X/s.scale))) - 1
		minY := int(math.Floor(float64(-s.origin.Y/s.scale))) - 1
		maxX := int(math.Ceil(float64((float32(s.viewSize.X)-s.origin.X)/s.scale))) + 1
		maxY := int(math.Ceil(float64((float32(s.viewSize.Y)-s.origin.Y)/s.scale))) + 1
		visibleRect = image.Rect(minX, minY, maxX, maxY)
		if !s.displayCrop.Empty() {
			visibleRect = visibleRect.Intersect(s.displayBounds())
		}
	}
	for _, t := range s.tiles {
		if cull {
			if !t.img.Rect.Overlaps(visibleRect) {
				continue
			}
		} else if !s.displayCrop.Empty() && !t.img.Rect.Overlaps(s.displayBounds()) {
			continue
		}
		// Each tile includes its neighbours' edge pixels and is drawn
		// overlapping them. Linear filtering then samples real neighbours at
		// tile borders, and antialiased tile edges fall on pixels a
		// neighbour paints with the same colours, so no seams appear.
		pos := s.origin.Add(f32.Pt(float32(t.at.X), float32(t.at.Y)).Mul(s.scale))
		s.paintImage(gtx, t.op, pos, filter)
	}
	return len(s.tiles) > 0
}

// drawCursor paints at the actual input hotspot, without a server round trip.
func (s *screen) drawCursor(gtx core.C) {
	if !s.pointerIn || s.scale == 0 || s.cursorHidden {
		return
	}
	if !s.hasCursor {
		return
	}
	scale := s.cursorScale(gtx)
	hot := f32.Pt(float32(s.cursorHot.X), float32(s.cursorHot.Y)).Mul(scale)
	// Cursor bitmaps are small; use their initialized base texture directly.
	filter := paint.FilterLinearNoMipmap
	if scale == 1 {
		filter = paint.FilterNearest
	}
	s.paintImageScale(gtx, s.cursor, s.pointerAt.Sub(hot), scale, filter)
}

func (s *screen) paintImage(gtx core.C, img paint.ImageOp, pos f32.Point, filter paint.ImageFilter) {
	s.paintImageScale(gtx, img, pos, s.scale, filter)
}

func (s *screen) paintImageScale(gtx core.C, img paint.ImageOp, pos f32.Point, scale float32, filter paint.ImageFilter) {
	s.paintImageClipped(gtx, img, pos, scale, filter, img.Size())
}

func (s *screen) paintImageClipped(gtx core.C, img paint.ImageOp, pos f32.Point, scale float32, filter paint.ImageFilter, visible image.Point) {
	tr := op.Affine(f32.AffineId().
		Scale(f32.Point{}, f32.Pt(scale, scale)).
		Offset(pos)).Push(gtx.Ops)
	cl := clip.Rect{Max: visible}.Push(gtx.Ops)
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
	return imagePt(ptOf(s.clampRemote(s.remoteF(p))))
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
			// Mobile backends wrap physical arrows as SystemEvent for local
			// focus navigation. Wildcard filters do not match system events;
			// reserve each arrow explicitly while the remote canvas is focused.
			key.Filter{Focus: s, Name: key.NameLeftArrow, Optional: allMods},
			key.Filter{Focus: s, Name: key.NameRightArrow, Optional: allMods},
			key.Filter{Focus: s, Name: key.NameUpArrow, Optional: allMods},
			key.Filter{Focus: s, Name: key.NameDownArrow, Optional: allMods},
			transfer.TargetFilter{Target: s, Type: "application/text"},
		)
		if !ok {
			break
		}
		switch ev := ev.(type) {
		case pointer.Event:
			if ev.Kind == pointer.Press || ev.Kind == pointer.Release || ev.Kind == pointer.Drag || ev.Kind == pointer.Cancel {
				inputtrace.Printf("raw pointer kind=%v source=%v id=%v position=%v buttons=%v modifiers=%v dpi=%v", ev.Kind, ev.Source, ev.PointerID, ev.Position, ev.Buttons, ev.Modifiers, gtx.Metric.PxPerDp)
			}
			if ev.Kind == pointer.Cancel {
				// Gio broadcasts cancellation without a source or pointer ID,
				// including when UIKit cancels a touch or another widget grabs it.
				// Clear every input owner before dispatching by source.
				s.cancelTouch()
				s.dismissSelection()
				s.pointer(gtx, ev) // release any physical mouse buttons as well
				continue
			}
			if s.handleKeyboardScroll(gtx, ev) {
				continue
			}
			if ev.Source == pointer.Touch {
				s.touchEvent(gtx, ev)
			} else {
				s.pointer(gtx, ev)
			}
		case key.EditEvent:
			if s.textInput != nil {
				s.textInput.edit(ev)
			} else if s.textEvents {
				s.typeText(ev.Text)
			} else if !s.windowsKeyboard && runtime.GOOS == "linux" && s.focused && ev.Text != "" && !isASCIIOnly(ev.Text) {
				// Forward non-ASCII IME commits (e.g. CJK / full-width punctuation
				// from Fcitx5/IBus on Linux Wayland) without duplicating ASCII keys.
				s.typeText(ev.Text)
			}
		case key.SelectionEvent:
			if s.textInput != nil {
				s.textInput.selection = key.Range(ev)
			}
		case key.CompositionEvent:
			if s.textInput != nil {
				s.textInput.composing = ev.Start >= 0 && ev.End > ev.Start
				if !s.textInput.composing {
					s.textInput.flush(s)
				}
			}
		case key.FocusEvent:
			if ev.Focus {
				lostFocus = false
				s.focused = true
				s.refocusing = false
				// The rich bridge reads native text/images. The classic iOS
				// reader stays disabled because it releases an empty value.
				s.requestClipboard(gtx)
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
	if s.textInput != nil && gtx.Enabled() {
		s.textInput.flush(s)
		s.textInput.sync(gtx, s)
	}
}

// localClipboard sends text copied on this device to the server, unless it
// is what the server itself last sent.
func (s *screen) localClipboard(ev transfer.DataEvent) {
	r := ev.Open()
	defer r.Close()
	if !s.clipboard || s.richClipboard() {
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

func (s *screen) richClipboard() bool {
	input, ok := s.input.(interface{ RichClipboard() bool })
	return ok && input.RichClipboard()
}

func (s *screen) requestClipboard(gtx core.C) {
	if !s.clipboard {
		return
	}
	if s.richClipboard() {
		if input, ok := s.input.(interface{ SyncClipboard() }); ok {
			input.SyncClipboard()
		}
	} else if runtime.GOOS != "ios" && runtime.GOOS != "android" {
		gtx.Execute(clipboard.ReadCmd{Tag: s})
	}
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
	// Enter/Leave can be synthesized when local controls change hit areas.
	// Only actual mouse activity should replace a finger-controlled pointer.
	if s.touchPointer && (ev.Kind == pointer.Enter || ev.Kind == pointer.Leave) {
		return
	}
	switch ev.Kind {
	case pointer.Enter, pointer.Move, pointer.Drag, pointer.Press, pointer.Release:
		s.touchPointer = false // a physical mouse owns the pointer until the next touch
		s.pointerIn, s.pointerAt = true, ev.Position
	case pointer.Leave:
		s.pointerIn = false
		return
	}
	if ev.Kind == pointer.Press || ev.Kind == pointer.Scroll {
		s.dismissSelection() // the mouse took over
	}
	switch ev.Kind {
	case pointer.Cancel:
		inputtrace.Printf("ui pointer cancel held=%#x last=%v", s.buttons, s.lastSent)
		// Gio strips the source from broadcast cancellation. End presses,
		// but keep the touch locator visible on an otherwise idle desktop.
		if !s.touchPointer {
			s.pointerIn = false
		}
		if s.buttons != 0 {
			s.buttons = 0
			s.input.Pointer(0, s.lastSent, false)
		}
		return
	}
	pos := s.remotePoint(ev.Position)
	if ev.Kind == pointer.Press || ev.Kind == pointer.Release || s.buttons != 0 {
		inputtrace.Printf("ui pointer kind=%v local=%v remote=%v view=%v picture=%dx%d origin=%v scale=%v dpi=%v video=%v cursorHot=%v cursorSize=%v", ev.Kind, ev.Position, pos, s.viewSize, s.uiW, s.uiH, s.origin, s.scale, gtx.Metric.PxPerDp, s.video, s.cursorHot, s.cursor.Size())
	}
	switch ev.Kind {
	case pointer.Enter:
		return
	case pointer.Press:
		s.canvasPressed = true
		if ev.Buttons.Contain(pointer.ButtonPrimary) {
			s.keyboardAnchor, s.keyboardAnchorSet = f32.Pt(float32(pos.X), float32(pos.Y)), true
		}
		// Clicking back into the window is when a viewer usually brings
		// text copied elsewhere, so offer the local clipboard then.
		s.resetTextInput()
		s.refocusing = true
		gtx.Execute(key.FocusCmd{Tag: s})
		if s.textEvents {
			// Mobile text, including a physical iPad keyboard, needs a native
			// first responder as well as router focus. UIKit hides the software
			// keyboard when hardware is attached; do not require opening our
			// on-screen key dock before a mouse can focus a remote text field.
			gtx.Execute(key.SoftKeyboardCmd{Show: true})
		}
		gtx.Execute(pointer.GrabCmd{Tag: s, ID: ev.PointerID})
		// Sync native formats before the click; ordinary iOS connections
		// retain the workaround for Gio's empty-text clipboard reader.
		s.requestClipboard(gtx)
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
	step := float32(max(1, gtx.Dp(unit.Dp(scrollStep*max(1, s.wheelDistanceFactor))))) // never 0: the loops below need progress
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

func isASCIIOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func (s *screen) key(ev key.Event) {
	if s.windowsKeyboard || s.syncDesktopMods {
		s.syncWindowsModifiers(ev)
	}
	s.dismissSelection() // typing changes or replaces the selection
	down := ev.State == key.Press
	if down && ev.Name != key.NameShift && ev.Name != key.NameCtrl && ev.Name != key.NameAlt && ev.Name != key.NameSuper && ev.Name != key.NameCommand {
		s.resetTextInput()
	}
	mapped := ev
	mapped.Name = s.mapKeyName(ev.Name)
	sym, ok := s.keys.keysym(mapped, down)
	if ok {
		s.input.Key(sym, down)
	}
}

// releaseAll lifts every key we pressed, so losing focus mid-chord does not
// leave a modifier stuck on the remote machine.
func (s *screen) releaseAll() {
	for _, remote := range s.nativeKeys {
		s.input.Key(remote, false)
	}
	clear(s.nativeKeys)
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
	visible := image.Pt(s.vidW, s.vidH)
	if f := s.pendingVideo; f.W > 0 {
		buffer, visible = f.Buffer, image.Pt(f.W, f.H)
	}
	if !s.lastVideo {
		buffer = 0
	}
	video.RetainBuffer(buffer)
	s.mu.Unlock()
	if buffer != 0 {
		defer video.ReleaseBuffer(buffer)
		if img := video.Snapshot(buffer); img != nil {
			if visible.X > 0 && visible.Y > 0 && visible.X <= img.Bounds().Dx() && visible.Y <= img.Bounds().Dy() {
				return img.SubImage(image.Rectangle{Max: visible})
			}
			return img
		}
	}
	s.fbLock.Lock()
	defer s.fbLock.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.final != nil {
		return s.final
	}
	if s.fb == nil || s.fb.Bounds().Empty() {
		return nil
	}
	return &image.RGBA{Pix: slices.Clone(s.fb.Pix), Stride: s.fb.W * 4, Rect: s.fb.Bounds()}
}

// stats counts distinct pictures included in UI draws, not decoder callbacks.
func (s *screen) stats() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.drawnFrames
}

func (s *screen) close() {
	if s.input != nil {
		s.input.Close()
	}
	// The client has stopped, so no more pictures arrive; the surface goes
	// unused once the UI stops drawing this screen.
	s.mu.Lock()
	vids := s.vids
	pending := s.pendingVideo.Buffer
	s.vids = [3]uintptr{}
	s.pendingVideo = video.Frame{}
	s.mu.Unlock()
	core.Update(func() {
		s.surf.Set(0, image.Point{})
		for _, b := range vids {
			video.ReleaseBuffer(b)
		}
		video.ReleaseBuffer(pending)
	})
}

// UI-thread only. Hidden sessions retain their latest state without scheduling
// frames or rebuilding textures. Resume consumes that state once.
func (s *screen) setRendering(active bool) {
	wasSuspended := s.renderSuspended.Swap(!active)
	if !active || !wasSuspended {
		return
	}
	s.drainCursor()
	s.mu.Lock()
	video := s.lastVideo
	s.mu.Unlock()
	if video {
		s.showVideo()
	} else {
		s.drain()
	}
}

func (s *screen) receiveCursor(img *image.RGBA, hot image.Point) {
	s.mu.Lock()
	s.pendingCursorImage, s.pendingCursorHot, s.cursorPending = img, hot, true
	post := !s.cursorPosted && !s.renderSuspended.Load()
	if post {
		s.cursorPosted = true
	}
	s.mu.Unlock()
	if post {
		core.Update(s.drainCursor)
	}
}
func (s *screen) drainCursor() {
	s.mu.Lock()
	s.cursorPosted = false
	if s.renderSuspended.Load() || !s.cursorPending {
		s.mu.Unlock()
		return
	}
	img, hot := s.pendingCursorImage, s.pendingCursorHot
	s.cursorPending = false
	s.pendingCursorImage = nil
	s.mu.Unlock()
	s.setCursor(img, hot)
}
