package ui

import (
	"context"
	"image"
	"math"

	"github.com/dyike/keel/gio/f32"

	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/internal/inputtrace"
	"github.com/dyike/mirage/internal/skydive"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func (s *sessionView) editRevision() (uint64, bool) {
	if s.screen != nil {
		if in, ok := s.screen.input.(interface{ EditRevision() uint64 }); ok {
			return in.EditRevision(), true
		}
	}
	return 0, false
}

// Every step is bound to the locked tab and the input revision left by
// the previous step. Any manual edit interrupts the operation.
func (s *sessionView) skydiveControl(ctx context.Context, v *skydiveSession, capture func() image.Image, cmd *skydive.Command, req *skydive.Step) {
	rev, tracked := s.editRevision()
	if s.screen != nil {
		_, hasBarrier := s.screen.input.(interface{ Written() <-chan bool })
		tracked = tracked && hasBarrier
	}
	if ctx.Err() != nil || !s.canSendSkydive(v) || !tracked || (cmd.Kind != "observe" && v.controlRevision != rev) {
		inputtrace.Skydive("computer.rejected id=%d reason=focus_or_manual_input", req.ID)
		req.Complete <- false
		return
	}
	v.controlRevision = rev
	if cmd.Kind == "observe" || cmd.Kind == "wait" {
		req.Complete <- true
		return
	}
	// Recheck on the UI thread after inference. A shortcut or paste must
	// not land in a window that became active while the model was busy.
	if req.Before != nil && (cmd.Kind == "type" || cmd.Kind == "key") {
		top := v.crop
		top.Max.Y = top.Min.Y + max(1, top.Dy()/7)
		if !targetUnchanged(req.Before, capture(), top) {
			inputtrace.Skydive("computer.rejected id=%d reason=window_changed", req.ID)
			req.Complete <- false
			return
		}
	}
	if cmd.Kind == "type" {
		done := s.skydivePaste(ctx, cmd.Text)
		v.controlRevision, _ = s.editRevision()
		go func() {
			select {
			case <-ctx.Done():
				return
			case ok := <-done:
				req.Complete <- ok
			}
		}()
		return
	}
	switch cmd.Kind {
	case "click", "drag":
		box := image.Rect(-24, -16, 25, 17).Add(req.Target).Intersect(v.crop)
		if !targetUnchanged(req.Before, capture(), box) {
			inputtrace.Skydive("computer.rejected id=%d reason=target_changed", req.ID)
			req.Complete <- false
			return
		}
	}
	s.sendSkydive(v, cmd, req.Target)
	v.controlRevision, _ = s.editRevision()
	s.skydiveWritten(ctx, req)
}

func (s *sessionView) skydiveWritten(ctx context.Context, req *skydive.Step) {
	done := s.screen.input.(interface{ Written() <-chan bool }).Written()
	go func() {
		select {
		case <-ctx.Done():
			return
		case ok := <-done:
			req.Complete <- ok
		}
	}()
}

func (s *sessionView) skydivePaste(ctx context.Context, text string) <-chan bool {
	scr := s.screen
	if input, ok := scr.input.(interface {
		PasteText(context.Context, string, func(error))
	}); ok && s.conn.Proto == connection.ProtocolMac && scr.clipboard && scr.richClipboard() {
		scr.dismissSelection()
		scr.resetTextInput()
		result := make(chan bool, 1)
		inputtrace.Skydive("input method=mac-confirmed-paste")
		input.PasteText(ctx, text, func(err error) { result <- err == nil })
		return result
	}
	inputtrace.Skydive("input method=keysyms")
	scr.typeText(text)
	return scr.input.(interface{ Written() <-chan bool }).Written()
}

func targetUnchanged(before, after image.Image, box image.Rectangle) bool {
	if before == nil || after == nil || box.Empty() || !box.In(before.Bounds()) || !box.In(after.Bounds()) {
		return false
	}
	var changed, n int
	for y := box.Min.Y; y < box.Max.Y; y += 2 {
		for x := box.Min.X; x < box.Max.X; x += 2 {
			r, g, b, _ := before.At(x, y).RGBA()
			u, v, w, _ := after.At(x, y).RGBA()
			diff := func(a, b uint32) bool { return max(a, b)-min(a, b) > 32*257 }
			if diff(r, u) || diff(g, v) || diff(b, w) {
				changed++
			}
			n++
		}
	}
	return changed*20 <= n
}

func (s *sessionView) canSendSkydive(v *skydiveSession) bool {
	scr := s.screen
	if s.skydive != v || s.a.sess != s || !s.canSkydive() || scr == nil || scr.input == nil ||
		!scr.viewLocked || scr.displayBounds() != v.crop ||
		scr.buttons != 0 || len(scr.keys.down) > 0 || len(scr.latch) > 0 || len(scr.touch.fingers) > 0 {
		return false
	}
	return true
}

func (s *sessionView) sendSkydive(v *skydiveSession, cmd *skydive.Command, pos image.Point) {
	scr := s.screen
	if !s.canSendSkydive(v) || !pos.In(v.crop) {
		return
	}
	pointer := func(mask uint8, pt image.Point) {
		if input, ok := scr.input.(interface{ ControlPointer(uint8, image.Point) }); ok {
			input.ControlPointer(mask, pt)
		} else {
			scr.input.Pointer(mask, pt, false)
		}
	}
	switch cmd.Kind {
	case "click", "move", "drag":
		pointer(0, pos)
		if cmd.Kind != "move" {
			scr.resetTextInput()
		}
		if cmd.Kind == "click" {
			if cmd.Button == rfb.ButtonLeft {
				scr.keyboardAnchor, scr.keyboardAnchorSet = f32.Pt(float32(pos.X), float32(pos.Y)), true
			}
			for range cmd.Count {
				pointer(cmd.Button, pos)
				pointer(0, pos)
			}
		}
		if cmd.Kind == "drag" {
			pointer(rfb.ButtonLeft, pos)
			// Enqueue a bounded path and release together. Cancellation cannot
			// leave a drag button held while waiting for the next inference.
			delta := cmd.End.Sub(pos)
			n := max(1, min(32, int(math.Ceil(math.Hypot(float64(delta.X), float64(delta.Y))/16))))
			for i := 1; i <= n; i++ {
				pointer(rfb.ButtonLeft, pos.Add(delta.Mul(i).Div(n)))
			}
			pos = cmd.End
			pointer(0, pos)
		}
		scr.lastSent = pos
		v.marker, v.marked = pos, true
		v.markerRev++
		select {
		case v.points <- pos:
		default:
		}
		inputtrace.Skydive("pointer action=%s crop_xy=%v frame=%v button=%#x count=%d", cmd.Kind, pos.Sub(v.crop.Min), pos, cmd.Button, cmd.Count)
	case "key":
		scr.resetTextInput()
		scr.input.Keys(cmd.Keys)
		inputtrace.Skydive("key queued=true chord=%s", cmd.Chord)
	case "scroll":
		if scr.lastSent.In(v.crop) {
			pos = scr.lastSent
		}
		d := cmd.Delta
		inputtrace.Skydive("scroll frame=%v remote_delta=%v smooth=%t", pos, d, scr.input.SmoothScroll())
		if scr.input.SmoothScroll() {
			scr.input.Scroll(pos, float32(d.X), float32(d.Y))
			return
		}
		// Standard RFB has only discrete wheel ticks, not pixel scrolling.
		wheel := func(px int, neg, positive uint8) {
			if px == 0 {
				return
			}
			bit := positive
			if px < 0 {
				bit = neg
				px = -px
			}
			for range min(64, max(1, (px+50)/100)) {
				scr.input.Pointer(bit, pos, false)
				scr.input.Pointer(0, pos, false)
			}
		}
		wheel(d.X, rfb.ButtonWheelLeft, rfb.ButtonWheelRight)
		wheel(d.Y, rfb.ButtonWheelUp, rfb.ButtonWheelDown)
	}
}
