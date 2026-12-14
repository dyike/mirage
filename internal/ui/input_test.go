package ui

import (
	"image"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

type inputEvent struct {
	isScroll bool
	delta    f32.Point
	isKey    bool
	isText   bool
	text     string
	move     bool
	sym      uint32
	down     bool
	buttons  uint8
	pos      image.Point
}

type recordedInput struct {
	q []inputEvent
}

var _ inputSink = (*recordedInput)(nil)

func (input *recordedInput) Pointer(buttons uint8, pos image.Point, move bool) {
	input.q = append(input.q, inputEvent{buttons: buttons, pos: pos, move: move})
}

func (input *recordedInput) Scroll(pos image.Point, deltaX, deltaY float32) {
	input.q = append(input.q, inputEvent{isScroll: true, pos: pos, delta: f32.Pt(deltaX, deltaY)})
}

func (input *recordedInput) Key(sym uint32, down bool) {
	input.q = append(input.q, inputEvent{isKey: true, sym: sym, down: down})
}

func (input *recordedInput) Keys(keys []rfb.Key) {
	for _, key := range keys {
		input.Key(key.Keysym, key.Down)
	}
}

func (input *recordedInput) CutText(text string) {
	input.q = append(input.q, inputEvent{isText: true, text: text})
}

func (*recordedInput) SmoothScroll() bool { return false }

func (*recordedInput) Close() {}
